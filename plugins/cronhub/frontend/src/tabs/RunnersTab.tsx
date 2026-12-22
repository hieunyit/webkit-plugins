import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { Badge, Button, Card, CardContent, ListPage } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Runner } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { RunnerRegisterDialog } from '../components/RunnerRegisterDialog';
import { Input } from '@hieunyit/webkit-ui';
import { useCronHubLabels } from '../lib/labels';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';

// Page cursor and size live in the URL; the runners endpoint has no server-side filters yet.
const URL_SPEC = { page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

export default function RunnersTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [registering, setRegistering] = useState(false);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  // Interim: replaced by the one-time token dialog in the enrollment step.
  const [token, setToken] = useState('');
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', scopeId, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: Number(url.page_size), page_token: url.page_token || undefined, include_total: true } }),
  });
  const paging = useUrlPagination(url.page_token, setUrl, runners.data?.next_page_token);

  const ask = (row: Runner, action: 'disable' | 'revoke' | 'reenroll') => {
    const target = [t('runner.targetLine', { name: row.name, env: L.env(row.env) })];
    const base = { id: row.id, version: row.version };
    const kinds = { disable: 'disableRunner', revoke: 'revokeRunner', reenroll: 'reenrollRunner' } as const;
    setSpec({
      title: action === 'disable' ? t('runner.dialog.disable', { name: row.name }) : action === 'revoke' ? t('runner.dialog.revoke', { name: row.name }) : t('runner.dialog.reenroll', { name: row.name }),
      target: [...target, action === 'disable' ? t('runner.consequence.disable') : action === 'revoke' ? t('runner.consequence.revoke') : t('runner.consequence.reenroll')],
      confirmLabel: L.action(action),
      danger: action !== 'reenroll',
      confirm: true,
      build: (reason) => ({ kind: kinds[action], ...base, reason }),
    });
  };
  const rowActions = (row: Runner): RowAction[] =>
    can.manage
      ? (['disable', 'revoke', 'reenroll'] as const).map((id) => ({ id, label: L.action(id), danger: id === 'revoke', ariaLabel: t('common.actionOn', { action: L.action(id), name: row.name }) }))
      : [];
  const handlers = useRef({ rowActions, ask });
  handlers.current = { rowActions, ask };
  const columns = useMemo<Columns<Runner>>(() => [
    { id: 'name', accessorKey: 'name', header: L.column('name') },
    { id: 'env', accessorKey: 'env', header: L.column('env'), cell: ({ getValue }: CellContext<Runner>) => L.env(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'enabled', accessorKey: 'enabled', header: L.column('enabled'), cell: ({ getValue }: CellContext<Runner>) => <Badge dot variant={getValue() ? 'success' : 'default'}>{L.yesNo(Boolean(getValue()))}</Badge> },
    { id: 'last_seen_at', accessorKey: 'last_seen_at', header: L.column('last_seen_at'), cell: ({ getValue }: CellContext<Runner>) => L.dateTime(getValue() as string | null), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Runner>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.ask(row.original, a as 'disable' | 'revoke' | 'reenroll')} /> },
  ], [L, t]);

  return (
    <>
      {token && (
        <Card className="border-[var(--wk-warning)]">
          <CardContent className="space-y-2 py-4">
            <strong>{t('runner.oneTimeToken')}</strong>
            <Input readOnly value={token} aria-label={t('runner.oneTimeToken')} />
            <p className="text-sm">{t('runner.tokenWarning')}</p>
            <Button variant="outline" onClick={() => setToken('')}>{t('common.close')}</Button>
          </CardContent>
        </Card>
      )}
      <ListPage<Runner>
        title={L.tab('runners')}
        headingLevel={2}
        primaryAction={<Button disabledReason={can.manage ? undefined : t('runner.requiresManage')} onClick={() => setRegistering(true)}>{t('runner.register')}</Button>}
        tableProps={{
          tableId: 'cronhub.runners',
          data: runners.data?.items ?? [],
          columns,
          isLoading: runners.isLoading,
          error: runners.error,
          onRetry: () => void runners.refetch(),
          getRowLabel: (row: Runner) => row.name,
          totalSize: runners.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('runner.emptyTitle'),
          emptyDescription: can.manage ? t('runner.emptyHint') : undefined,
        }}
      />
      <RunnerRegisterDialog open={registering} onClose={() => setRegistering(false)} onRegistered={setToken} />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} onDone={(r) => setToken(r?.enrollment_token ?? '')} />
    </>
  );
}
