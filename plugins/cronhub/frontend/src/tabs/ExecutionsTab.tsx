import { useMemo, useRef } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useUrlState } from '@hieunyit/webkit-app';
import { Input, ListPage } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { RunStatusBadge } from '../components/badges';
import { RowActions, type RowAction } from '../components/RowActions';
import { useActionRunner } from '../hooks/useActionRunner';
import type { CellContext, Columns } from '../lib/columns';
import { useCronHubLabels } from '../lib/labels';
import { executionPath, useCronHubNavigate } from '../lib/nav';
import { toRunRows, type RunRow } from '../lib/rows';

// TODO(backend pagination): the runs endpoint returns at most 500 rows with no cursor; paging is client-side for now.
const URL_SPEC = {
  q: { default: '' },
  status: { default: '', oneOf: ['', 'queued', 'claimed', 'running', 'cancel_requested', 'unknown', 'succeeded', 'failed', 'timed_out', 'cancelled', 'policy_denied', 'missed', 'skipped_maintenance', 'skipped_overlap'] },
  trigger: { default: '', oneOf: ['', 'schedule', 'manual'] },
} as const;
const STATUSES = ['queued', 'claimed', 'running', 'cancel_requested', 'unknown', 'succeeded', 'failed', 'timed_out', 'cancelled', 'policy_denied', 'missed', 'skipped_maintenance', 'skipped_overlap'] as const;

export default function ExecutionsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [url, setUrl] = useUrlState(URL_SPEC);
  const runs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runs', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runs', { query: { scope_id: scopeId } }),
  });
  const items = useMemo(
    () => toRunRows(runs.data?.items ?? []).filter((r) => (!url.status || r.status === url.status) && (!url.trigger || r.trigger_kind === url.trigger)),
    [runs.data, url.status, url.trigger],
  );
  const rowActions = (row: RunRow): RowAction[] =>
    can.cancel && ['queued', 'running'].includes(row.status)
      ? [{ id: 'cancel', label: L.action('cancel'), danger: true, ariaLabel: t('common.actionOn', { action: L.action('cancel'), name: row.slug }) }]
      : [];
  const onAction = (row: RunRow) => runner.run({ kind: 'cancelAttempt', id: row.attempt_id, version: row.version, reason: runner.reason });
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
      {can.cancel && <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />}
      <ListPage<RunRow>
        title={L.tab('executions')}
        headingLevel={2}
        clientSide
        searchValue={url.q}
        onSearchChange={(v) => setUrl({ q: v }, { replace: true })}
        filters={[
          { key: 'status', label: L.column('status'), value: url.status, onChange: (v) => setUrl({ status: v }), options: STATUSES.map((v) => ({ value: v, label: L.status(v) })) },
          { key: 'trigger', label: L.column('trigger_kind'), value: url.trigger, onChange: (v) => setUrl({ trigger: v }), options: (['schedule', 'manual'] as const).map((v) => ({ value: v, label: L.trigger(v) })) },
        ]}
        onClearAllFilters={() => setUrl({ q: '', status: '', trigger: '' })}
        tableProps={{
          tableId: 'cronhub.executions',
          data: items,
          columns,
          isLoading: runs.isLoading,
          error: runs.error,
          onRetry: () => void runs.refetch(),
          onRowClick: (row: RunRow) => go(executionPath(row.attempt_id)),
          getRowLabel: (row: RunRow) => row.slug,
          emptyTitle: t('run.emptyTitle'),
        }}
      />
      {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
    </>
  );
}
