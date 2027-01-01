import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { Badge, Button, ListPage, type ListFilter } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Runner } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { FilterProblems } from '../components/FilterProblems';
import { RunnerDetailDialog } from '../components/RunnerDetailDialog';
import { RunnerRegisterDialog } from '../components/RunnerRegisterDialog';
import { EnrollmentTokenDialog } from '../components/EnrollmentTokenDialog';
import { useEnrollmentToken } from '../hooks/useEnrollmentToken';
import { launcherUnavailable } from '../lib/capabilities';
import { BOOLEANS, ENVIRONMENTS, filterProblems, searchParam, toBoolean } from '../lib/filters';
import { useCronHubLabels } from '../lib/labels';
import { runnerActionsFor } from '../lib/rules';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';
import { useScopeId } from '../lib/scope';

// Filters, search, page cursor and size live in the URL; the server filters and binds them into page_token, and
// useUrlState drops page_token whenever a filter changes.
const URL_SPEC = {
  q: { default: '' },
  enabled: { default: '', oneOf: ['', ...BOOLEANS] },
  revoked: { default: '', oneOf: ['', ...BOOLEANS] },
  env: { default: '', oneOf: ['', ...ENVIRONMENTS] },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

export default function RunnersTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [registering, setRegistering] = useState(false);
  const [opened, setOpened] = useState<Runner | null>(null);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const enrollment = useEnrollmentToken();
  // The runner a Re-enroll was asked for: its environment is not in the action reply.
  const reenrolling = useRef<Runner | null>(null);
  const filterKey = [url.q, url.enabled, url.revoked, url.env].join('|');
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', scopeId, filterKey, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runners', {
      query: {
        scope_id: scopeId,
        page_size: Number(url.page_size),
        page_token: url.page_token || undefined,
        include_total: true,
        q: searchParam(url.q),
        enabled: toBoolean(url.enabled),
        revoked: toBoolean(url.revoked),
        env: url.env || undefined,
      },
    }),
  });
  const problems = filterProblems(runners.error);
  const yesNo = BOOLEANS.map((v) => ({ value: v, label: L.yesNo(v === 'true') }));
  const filters: ListFilter[] = [
    { key: 'enabled', label: L.filter('enabled'), value: url.enabled, options: yesNo, onChange: (v) => setUrl({ enabled: v }) },
    { key: 'revoked', label: L.filter('revoked'), value: url.revoked, options: yesNo, onChange: (v) => setUrl({ revoked: v }) },
    { key: 'env', label: L.filter('env'), value: url.env, options: ENVIRONMENTS.map((v) => ({ value: v, label: L.env(v) })), onChange: (v) => setUrl({ env: v }) },
  ];
  const filterLabels = Object.fromEntries(['q', 'enabled', 'revoked', 'env'].map((k) => [k, L.filter(k)]));
  const paging = useUrlPagination(url.page_token, setUrl, runners.data?.next_page_token);

  const ask = (row: Runner, action: 'disable' | 'revoke' | 'reenroll') => {
    const target = [t('runner.targetLine', { name: row.name, env: L.env(row.env) })];
    const base = { id: row.id, version: row.version };
    if (action === 'reenroll') reenrolling.current = row;
    const kinds = { disable: 'disableRunner', revoke: 'revokeRunner', reenroll: 'reenrollRunner' } as const;
    setSpec({
      title: action === 'disable' ? t('runner.dialog.disable', { name: row.name }) : action === 'revoke' ? t('runner.dialog.revoke', { name: row.name }) : t('runner.dialog.reenroll', { name: row.name }),
      target: [...target, action === 'disable' ? t('runner.consequence.disable') : action === 'revoke' ? t('runner.consequence.revoke') : t('runner.consequence.reenroll')],
      confirmLabel: L.action(action),
      danger: action !== 'reenroll',
      confirm: true,
      // Core only lets the service account's owner re-enroll; the runner does not expose its owner, so a 403 is explained.
      forbiddenMessage: action === 'reenroll' ? t('runner.reenrollForbidden') : undefined,
      build: (reason) => ({ kind: kinds[action], ...base, reason }),
    });
  };
  const rowActions = (row: Runner): RowAction[] =>
    can.manage
      ? runnerActionsFor(row).map((id) => ({ id, label: L.action(id), danger: id === 'revoke', ariaLabel: t('common.actionOn', { action: L.action(id), name: row.name }) }))
      : [];
  const handlers = useRef({ rowActions, ask });
  handlers.current = { rowActions, ask };
  const columns = useMemo<Columns<Runner>>(() => [
    { id: 'name', accessorKey: 'name', header: L.column('name'), cell: ({ row }: CellContext<Runner>) => (
      <span className="inline-flex flex-wrap items-center gap-2">{row.original.name}{row.original.enabled && !row.original.revoked_at && launcherUnavailable(row.original) && <Badge variant="warning" data-testid="launcher-unavailable-badge">{t('runner.launcherUnavailableBadge')}</Badge>}</span>
    ) },
    { id: 'env', accessorKey: 'env', header: L.column('env'), cell: ({ getValue }: CellContext<Runner>) => L.env(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'enabled', accessorKey: 'enabled', header: L.column('enabled'), cell: ({ getValue }: CellContext<Runner>) => <Badge dot variant={getValue() ? 'success' : 'default'}>{L.yesNo(Boolean(getValue()))}</Badge> },
    { id: 'last_seen_at', accessorKey: 'last_seen_at', header: L.column('last_seen_at'), cell: ({ getValue }: CellContext<Runner>) => L.dateTime(getValue() as string | null), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Runner>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.ask(row.original, a as 'disable' | 'revoke' | 'reenroll')} /> },
  ], [L, t]);

  return (
    <>
      <FilterProblems id="cronhub-runners-filter-problems" problems={problems} labels={filterLabels} />
      <ListPage<Runner>
        title={L.tab('runners')}
        headingLevel={2}
        searchValue={url.q}
        onSearchChange={(q) => setUrl({ q }, { replace: true })}
        searchDebounceMs={300}
        searchPlaceholder={t('filters.searchRunners')}
        filters={filters}
        onClearAllFilters={() => setUrl({ q: '', enabled: '', revoked: '', env: '' })}
        primaryAction={<Button disabledReason={can.manage ? undefined : t('runner.requiresManage')} onClick={() => setRegistering(true)}>{t('runner.register')}</Button>}
        tableProps={{
          tableId: 'cronhub.runners',
          data: runners.data?.items ?? [],
          columns,
          isLoading: runners.isLoading,
          error: problems.length > 0 ? null : runners.error,
          filtered: Boolean(searchParam(url.q) || url.enabled || url.revoked || url.env),
          onRetry: () => void runners.refetch(),
          getRowLabel: (row: Runner) => row.name,
          onRowClick: (row: Runner) => setOpened(row),
          totalSize: runners.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('runner.emptyTitle'),
          emptyDescription: can.manage ? t('runner.emptyHint') : undefined,
        }}
      />
      <RunnerDetailDialog runner={opened} onClose={() => setOpened(null)} />
      <RunnerRegisterDialog open={registering} onClose={() => setRegistering(false)} onRegistered={enrollment.show} />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} onDone={(r, action) => {
        if (action.kind !== 'reenrollRunner') return;
        const row = reenrolling.current;
        reenrolling.current = null;
        enrollment.show(r?.enrollment_token ?? '', row ? { runnerId: row.id, env: row.env, expiresAt: r?.expires_at, reenroll: true } : undefined);
      }} />
      <EnrollmentTokenDialog token={enrollment.token} replayed={enrollment.replayed} context={enrollment.context} onClose={enrollment.clear} />
    </>
  );
}
