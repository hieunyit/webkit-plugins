import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { Badge, Button, ListPage, type ListFilter } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Script } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { Digest } from '../components/Digest';
import { FilterProblems } from '../components/FilterProblems';
import { RowActions, type RowAction } from '../components/RowActions';
import { ScriptEditorDialog, interpreterLabel } from '../components/ScriptEditorDialog';
import type { CellContext, Columns } from '../lib/columns';
import { BOOLEANS, SCRIPT_INTERPRETERS, filterProblems, searchParam, toBoolean } from '../lib/filters';
import { useCronHubLabels } from '../lib/labels';
import { scriptPath, useCronHubNavigate } from '../lib/nav';
import { useScopeId } from '../lib/scope';

const URL_SPEC = {
  q: { default: '' },
  interpreter: { default: '', oneOf: ['', ...SCRIPT_INTERPRETERS] },
  archived: { default: '', oneOf: ['', ...BOOLEANS] },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

/** Managed scripts of the workspace: metadata only (name, latest version, digest, interpreter, size), never source. */
export default function ScriptsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [editor, setEditor] = useState<{ script: Script | null } | null>(null);
  const [spec, setSpec] = useState<ActionSpec | null>(null);

  const filterKey = [url.q, url.interpreter, url.archived].join('|');
  const scripts = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'scripts', scopeId, filterKey, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/scripts', {
      query: {
        scope_id: scopeId,
        page_size: Number(url.page_size),
        page_token: url.page_token || undefined,
        include_total: true,
        q: searchParam(url.q),
        interpreter: url.interpreter ? (url.interpreter as (typeof SCRIPT_INTERPRETERS)[number]) : undefined,
        archived: toBoolean(url.archived),
      },
    }),
  });
  const problems = filterProblems(scripts.error);
  const filterLabels = Object.fromEntries(['q', 'interpreter', 'archived'].map((k) => [k, L.filter(k)]));
  const filters: ListFilter[] = [
    { key: 'interpreter', label: L.filter('interpreter'), value: url.interpreter, options: SCRIPT_INTERPRETERS.map((v) => ({ value: v, label: interpreterLabel(t, v) })), onChange: (v) => setUrl({ interpreter: v }) },
    { key: 'archived', label: L.filter('archived'), value: url.archived, options: [{ value: 'false', label: t('script.activeOnly') }, { value: 'true', label: t('script.archivedOnly') }], onChange: (v) => setUrl({ archived: v }) },
  ];
  const paging = useUrlPagination(url.page_token, setUrl, scripts.data?.next_page_token);

  const rowActions = (row: Script): RowAction[] => {
    if (!can.write || row.archived_at) return [];
    return (['addVersion', 'archive'] as const).map((id) => ({ id, label: L.action(id), danger: id === 'archive', ariaLabel: t('common.actionOn', { action: L.action(id), name: row.slug }) }));
  };
  const ask = (row: Script, action: string) => {
    if (action === 'addVersion') return setEditor({ script: row });
    setSpec(archiveSpec(t, L, row));
  };
  const handlers = useRef({ rowActions, ask });
  handlers.current = { rowActions, ask };
  const columns = useMemo<Columns<Script>>(() => [
    { id: 'slug', accessorKey: 'slug', header: L.column('slug') },
    { id: 'name', accessorKey: 'name', header: L.column('name'), meta: { hideOnMobile: true } },
    { id: 'interpreter', accessorFn: (s: Script) => s.latest_interpreter ?? '', header: L.column('interpreter'), cell: ({ row }: CellContext<Script>) => (row.original.latest_interpreter ? interpreterLabel(t, row.original.latest_interpreter) : t('common.notSet')) },
    { id: 'latest_version', accessorFn: (s: Script) => s.latest_version_number ?? 0, header: L.column('latest_version'), cell: ({ row }: CellContext<Script>) => (row.original.latest_version_number ? `v${row.original.latest_version_number}` : t('common.notSet')) },
    { id: 'digest', accessorFn: (s: Script) => s.latest_sha256 ?? '', header: L.column('digest'), enableSorting: false, cell: ({ row }: CellContext<Script>) => <Digest value={row.original.latest_sha256} />, meta: { hideOnMobile: true } },
    { id: 'size', accessorFn: (s: Script) => s.latest_size_bytes ?? 0, header: L.column('size'), cell: ({ row }: CellContext<Script>) => (row.original.latest_size_bytes != null ? t('script.bytes', { count: row.original.latest_size_bytes }) : ''), meta: { hideOnMobile: true } },
    { id: 'archived', accessorFn: (s: Script) => s.archived_at ?? '', header: L.column('archived'), cell: ({ row }: CellContext<Script>) => (row.original.archived_at ? <Badge variant="warning">{t('script.archivedBadge')}</Badge> : null) },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Script>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.ask(row.original, a)} /> },
  ], [L, t]);

  return (
    <>
      <FilterProblems id="cronhub-scripts-filter-problems" problems={problems} labels={filterLabels} />
      <ListPage<Script>
        title={L.tab('scripts')}
        description={t('script.listHint')}
        headingLevel={2}
        searchValue={url.q}
        onSearchChange={(q) => setUrl({ q }, { replace: true })}
        searchDebounceMs={300}
        searchPlaceholder={t('filters.searchScripts')}
        filters={filters}
        onClearAllFilters={() => setUrl({ q: '', interpreter: '', archived: '' })}
        primaryAction={<Button disabledReason={can.write ? undefined : t('job.requiresWrite')} onClick={() => setEditor({ script: null })}>{t('script.createAction')}</Button>}
        tableProps={{
          tableId: 'cronhub.scripts',
          data: scripts.data?.items ?? [],
          columns,
          isLoading: scripts.isLoading,
          error: problems.length > 0 ? null : scripts.error,
          filtered: Boolean(searchParam(url.q) || url.interpreter || url.archived),
          onRetry: () => void scripts.refetch(),
          onRowClick: (row: Script) => go(scriptPath(row.id)),
          getRowLabel: (row: Script) => row.slug,
          onCreate: can.write ? () => setEditor({ script: null }) : undefined,
          createLabel: t('script.createAction'),
          totalSize: scripts.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('script.emptyTitle'),
          emptyDescription: can.write ? t('script.emptyHint') : undefined,
        }}
      />
      <ScriptEditorDialog open={editor !== null} scriptId={editor?.script?.id ?? null} onClose={() => setEditor(null)} onSaved={(r) => { if (!editor?.script && r?.id) go(scriptPath(r.id)); }} />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
    </>
  );
}

export function archiveSpec(t: (k: string, o?: Record<string, unknown>) => string, L: { action: (a: string) => string }, row: Pick<Script, 'id' | 'slug' | 'version'>): ActionSpec {
  return {
    title: t('script.dialog.archive', { slug: row.slug }),
    target: [t('script.targetLine', { slug: row.slug }), t('script.consequence.archive')],
    confirmLabel: L.action('archive'),
    danger: true,
    confirm: true,
    build: (reason) => ({ kind: 'archiveScript', id: row.id, version: row.version, reason }),
  };
}
