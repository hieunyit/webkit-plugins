import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { ListPage } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { RunStatusBadge } from '../components/badges';
import { RowActions, type RowAction } from '../components/RowActions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import type { CellContext, Columns } from '../lib/columns';
import { useCronHubLabels } from '../lib/labels';
import { executionPath, useCronHubNavigate } from '../lib/nav';
import { toRunRows, type RunRow } from '../lib/rows';

// Page cursor and size live in the URL. The runs endpoint has no server-side filters yet, so no client-side filter is
// offered: it would only filter the visible page.
const URL_SPEC = { page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

export default function ExecutionsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const runs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runs', scopeId, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runs', { query: { scope_id: scopeId, page_size: Number(url.page_size), page_token: url.page_token || undefined, include_total: true } }),
  });
  const paging = useUrlPagination(url.page_token, setUrl, runs.data?.next_page_token);
  const items = useMemo(() => toRunRows(runs.data?.items ?? []), [runs.data]);
  const rowActions = (row: RunRow): RowAction[] =>
    can.cancel && ['queued', 'running'].includes(row.status)
      ? [{ id: 'cancel', label: L.action('cancel'), danger: true, ariaLabel: t('common.actionOn', { action: L.action('cancel'), name: row.slug }) }]
      : [];
  const onAction = (row: RunRow) =>
    setSpec({
      title: t('run.cancelTitle', { name: row.slug }),
      target: [t('run.cancelTarget', { name: row.slug, runner: row.runner_name, status: L.status(row.status) }), t('run.cancelScope')],
      confirmLabel: L.action('cancel'),
      danger: true,
      confirm: true,
      build: (reason) => ({ kind: 'cancelAttempt', id: row.attempt_id, version: row.version, reason }),
    });
  const handlers = useRef({ rowActions, onAction });
  handlers.current = { rowActions, onAction };
  const columns = useMemo<Columns<RunRow>>(() => [
    { id: 'slug', accessorKey: 'slug', header: L.column('slug') },
    { id: 'runner_name', accessorKey: 'runner_name', header: L.column('runner_name'), meta: { hideOnMobile: true } },
    { id: 'status', accessorKey: 'status', header: L.column('status'), cell: ({ getValue }: CellContext<RunRow>) => <RunStatusBadge status={String(getValue())} /> },
    { id: 'trigger_kind', accessorKey: 'trigger_kind', header: L.column('trigger_kind'), cell: ({ getValue }: CellContext<RunRow>) => L.trigger(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'created_at', accessorKey: 'created_at', header: L.column('created_at'), cell: ({ getValue }: CellContext<RunRow>) => L.dateTime(String(getValue())) },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<RunRow>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={() => handlers.current.onAction(row.original)} /> },
  ], [L, t]);
  return (
    <>
      <ListPage<RunRow>
        title={L.tab('executions')}
        headingLevel={2}
        tableProps={{
          tableId: 'cronhub.executions',
          data: items,
          columns,
          isLoading: runs.isLoading,
          error: runs.error,
          onRetry: () => void runs.refetch(),
          onRowClick: (row: RunRow) => go(executionPath(row.attempt_id)),
          getRowLabel: (row: RunRow) => row.slug,
          totalSize: runs.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('run.emptyTitle'),
        }}
      />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
    </>
  );
}
