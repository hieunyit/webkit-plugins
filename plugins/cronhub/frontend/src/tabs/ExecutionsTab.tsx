import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { ListPage, type ListFilter } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { RunStatusBadge } from '../components/badges';
import { RowActions, type RowAction } from '../components/RowActions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { ReconcileDialog, type ReconcileTarget } from '../components/ReconcileDialog';
import { FilterProblems } from '../components/FilterProblems';
import { TimeRangeFilter } from '../components/TimeRangeFilter';
import type { CellContext, Columns } from '../lib/columns';
import { RUN_STATUSES, TRIGGER_KINDS, filterProblems, toInstant } from '../lib/filters';
import { useCronHubLabels } from '../lib/labels';
import { canCancelAttempt, canReconcileAttempt } from '../lib/rules';
import { MAX_PAGE_SIZE } from '../lib/pages';
import { executionPath, useCronHubNavigate } from '../lib/nav';
import { toRunRows, type RunRow } from '../lib/rows';

// Filters, page cursor and size live in the URL. The server filters and binds the filters into page_token;
// useUrlState drops page_token whenever a filter changes. The created-at bounds are kept as `datetime-local` text.
const URL_SPEC = {
  status: { default: '', oneOf: ['', ...RUN_STATUSES] },
  trigger_kind: { default: '', oneOf: ['', ...TRIGGER_KINDS] },
  runner_id: { default: '' },
  job_id: { default: '' },
  after: { default: '' },
  before: { default: '' },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

export default function ExecutionsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const [reconciling, setReconciling] = useState<ReconcileTarget | null>(null);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const filterKey = [url.status, url.trigger_kind, url.runner_id, url.job_id, url.after, url.before].join('|');
  const runs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runs', scopeId, filterKey, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runs', {
      query: {
        scope_id: scopeId,
        page_size: Number(url.page_size),
        page_token: url.page_token || undefined,
        include_total: true,
        status: url.status ? (url.status as (typeof RUN_STATUSES)[number]) : undefined,
        trigger_kind: url.trigger_kind ? (url.trigger_kind as (typeof TRIGGER_KINDS)[number]) : undefined,
        runner_id: url.runner_id || undefined,
        job_id: url.job_id || undefined,
        created_at_after: toInstant(url.after),
        created_at_before: toInstant(url.before),
      },
    }),
  });
  // Pickers for the runner and job filters: the first page of each list (largest page the API serves).
  const runnerOptions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', 'options', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE } }),
  });
  const jobOptions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'jobs', 'options', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE } }),
  });
  const problems = filterProblems(runs.error);
  const invalid = (param: string) => problems.some((p) => p.parameter === param);
  const filters: ListFilter[] = [
    { key: 'status', label: L.filter('status'), value: url.status, options: RUN_STATUSES.map((v) => ({ value: v, label: L.status(v) })), onChange: (v) => setUrl({ status: v }) },
    { key: 'trigger_kind', label: L.filter('trigger_kind'), value: url.trigger_kind, options: TRIGGER_KINDS.map((v) => ({ value: v, label: L.trigger(v) })), onChange: (v) => setUrl({ trigger_kind: v }) },
    { key: 'runner_id', label: L.filter('runner_id'), value: url.runner_id, options: (runnerOptions.data?.items ?? []).map((r) => ({ value: r.id, label: r.name })), onChange: (v) => setUrl({ runner_id: v }) },
    { key: 'job_id', label: L.filter('job_id'), value: url.job_id, options: (jobOptions.data?.items ?? []).map((j) => ({ value: j.id, label: j.slug })), onChange: (v) => setUrl({ job_id: v }) },
  ];
  const filterLabels = Object.fromEntries(['status', 'trigger_kind', 'runner_id', 'job_id', 'created_at_after', 'created_at_before'].map((k) => [k, L.filter(k)]));
  const anyFilter = Boolean(url.status || url.trigger_kind || url.runner_id || url.job_id || url.after || url.before);
  const paging = useUrlPagination(url.page_token, setUrl, runs.data?.next_page_token);
  const items = useMemo(() => toRunRows(runs.data?.items ?? []), [runs.data]);
  const rowActions = (row: RunRow): RowAction[] => [
    ...(can.cancel && canCancelAttempt(row.status)
      ? [{ id: 'cancel', label: L.action('cancel'), danger: true, ariaLabel: t('common.actionOn', { action: L.action('cancel'), name: row.slug }) }]
      : []),
    ...(can.manage && canReconcileAttempt(row.status)
      ? [{ id: 'reconcile', label: L.action('reconcile'), ariaLabel: t('common.actionOn', { action: L.action('reconcile'), name: row.slug }) }]
      : []),
  ];
  const onAction = (row: RunRow, action: string) => {
    if (action === 'reconcile') {
      setReconciling({ executionId: row.execution_id, attemptId: row.attempt_id, version: row.version, slug: row.slug, runnerName: row.runner_name, status: row.status, startedAt: row.started_at });
      return;
    }
    setSpec({
      title: t('run.cancelTitle', { name: row.slug }),
      target: [t('run.cancelTarget', { name: row.slug, runner: row.runner_name, status: L.status(row.status) }), t('run.cancelScope')],
      confirmLabel: L.action('cancel'),
      danger: true,
      confirm: true,
      build: (reason) => ({ kind: 'cancelAttempt', id: row.attempt_id, version: row.version, reason }),
    });
  };
  const handlers = useRef({ rowActions, onAction });
  handlers.current = { rowActions, onAction };
  const columns = useMemo<Columns<RunRow>>(() => [
    { id: 'slug', accessorKey: 'slug', header: L.column('slug') },
    { id: 'runner_name', accessorKey: 'runner_name', header: L.column('runner_name'), meta: { hideOnMobile: true } },
    { id: 'status', accessorKey: 'status', header: L.column('status'), cell: ({ getValue }: CellContext<RunRow>) => <RunStatusBadge status={String(getValue())} /> },
    { id: 'trigger_kind', accessorKey: 'trigger_kind', header: L.column('trigger_kind'), cell: ({ getValue }: CellContext<RunRow>) => L.trigger(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'created_at', accessorKey: 'created_at', header: L.column('created_at'), cell: ({ getValue }: CellContext<RunRow>) => L.dateTime(String(getValue())) },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<RunRow>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.onAction(row.original, a)} /> },
  ], [L, t]);
  return (
    <>
      <FilterProblems id="cronhub-runs-filter-problems" problems={problems} labels={filterLabels} />
      <ListPage<RunRow>
        title={L.tab('executions')}
        headingLevel={2}
        filters={filters}
        filterControls={
          <TimeRangeFilter
            after={url.after}
            before={url.before}
            onAfter={(after) => setUrl({ after })}
            onBefore={(before) => setUrl({ before })}
            errorId="cronhub-runs-filter-problems"
            afterInvalid={invalid('created_at_after')}
            beforeInvalid={invalid('created_at_before')}
          />
        }
        onClearAllFilters={() => setUrl({ status: '', trigger_kind: '', runner_id: '', job_id: '', after: '', before: '' })}
        tableProps={{
          tableId: 'cronhub.executions',
          data: items,
          columns,
          isLoading: runs.isLoading,
          error: problems.length > 0 ? null : runs.error,
          filtered: anyFilter,
          onRetry: () => void runs.refetch(),
          onRowClick: (row: RunRow) => go(executionPath(row.execution_id)),
          getRowLabel: (row: RunRow) => row.slug,
          totalSize: runs.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('run.emptyTitle'),
        }}
      />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
      <ReconcileDialog target={reconciling} onClose={() => setReconciling(null)} />
    </>
  );
}
