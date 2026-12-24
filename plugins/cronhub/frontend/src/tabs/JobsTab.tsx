import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { Badge, Button, ListPage, type ListFilter } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { FilterProblems } from '../components/FilterProblems';
import { RevisionStateBadge, RootBadge } from '../components/badges';
import { JobEditDialog } from '../components/JobEditDialog';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';
import { APPROVAL_KINDS, ENVIRONMENTS, JOB_MODES, JOB_STATES, TASK_KINDS, filterProblems, searchParam } from '../lib/filters';
import { ROOT_ACCOUNT, isRoot } from '../lib/scriptJobs';
import { useCronHubLabels } from '../lib/labels';
import { canRunJob } from '../lib/rules';
import { jobPath, useCronHubNavigate } from '../lib/nav';
import { useScopeId } from '../lib/scope';

// Filters, search, page cursor and size live in the URL so a list position can be shared and survives back/forward.
// The API filters server-side and binds the filters into page_token; useUrlState drops page_token whenever a filter
// changes, so the next request starts at the first page.
const URL_SPEC = {
  q: { default: '' },
  latest_state: { default: '', oneOf: ['', ...JOB_STATES] },
  mode: { default: '', oneOf: ['', ...JOB_MODES] },
  env: { default: '', oneOf: ['', ...ENVIRONMENTS] },
  approval_kind: { default: '', oneOf: ['', ...APPROVAL_KINDS] },
  task_kind: { default: '', oneOf: ['', ...TASK_KINDS] },
  // The API takes account names; the list offers the one that needs a label (root).
  run_as: { default: '', oneOf: ['', ROOT_ACCOUNT] },
  page_token: PAGE_TOKEN_FIELD,
  page_size: PAGE_SIZE_FIELD,
} as const;

type JobActionId = 'revise' | 'approve' | 'publish' | 'run' | 'pause' | 'resume';

export default function JobsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [editor, setEditor] = useState<{ job: Job | null } | null>(null);
  const [spec, setSpec] = useState<ActionSpec | null>(null);

  const filterKey = [url.q, url.latest_state, url.mode, url.env, url.approval_kind, url.task_kind, url.run_as].join('|');
  const jobs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'jobs', scopeId, filterKey, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs', {
      query: {
        scope_id: scopeId,
        page_size: Number(url.page_size),
        page_token: url.page_token || undefined,
        include_total: true,
        q: searchParam(url.q),
        latest_state: url.latest_state ? (url.latest_state as (typeof JOB_STATES)[number]) : undefined,
        mode: url.mode ? (url.mode as (typeof JOB_MODES)[number]) : undefined,
        env: url.env || undefined,
        approval_kind: url.approval_kind ? (url.approval_kind as (typeof APPROVAL_KINDS)[number]) : undefined,
        task_kind: url.task_kind ? (url.task_kind as (typeof TASK_KINDS)[number]) : undefined,
        run_as: url.run_as || undefined,
      },
    }),
  });
  const problems = filterProblems(jobs.error);
  const filterLabels = Object.fromEntries(['q', 'latest_state', 'mode', 'env', 'approval_kind', 'task_kind', 'run_as'].map((k) => [k, L.filter(k)]));
  const filters: ListFilter[] = [
    { key: 'latest_state', label: L.filter('latest_state'), value: url.latest_state, options: JOB_STATES.map((v) => ({ value: v, label: L.revisionState(v) })), onChange: (v) => setUrl({ latest_state: v }) },
    { key: 'mode', label: L.filter('mode'), value: url.mode, options: JOB_MODES.map((v) => ({ value: v, label: L.mode(v) })), onChange: (v) => setUrl({ mode: v }) },
    { key: 'env', label: L.filter('env'), value: url.env, options: ENVIRONMENTS.map((v) => ({ value: v, label: L.env(v) })), onChange: (v) => setUrl({ env: v }) },
    { key: 'approval_kind', label: L.filter('approval_kind'), value: url.approval_kind, options: APPROVAL_KINDS.map((v) => ({ value: v, label: v === 'self' ? t('job.approvalKind.self') : t('job.approvalKind.independent') })), onChange: (v) => setUrl({ approval_kind: v }) },
    { key: 'task_kind', label: L.filter('task_kind'), value: url.task_kind, options: TASK_KINDS.map((v) => ({ value: v, label: L.taskKind(v) })), onChange: (v) => setUrl({ task_kind: v }) },
    { key: 'run_as', label: L.filter('run_as'), value: url.run_as, options: [{ value: ROOT_ACCOUNT, label: t('job.script.rootBadge') }], onChange: (v) => setUrl({ run_as: v }) },
  ];
  const paging = useUrlPagination(url.page_token, setUrl, jobs.data?.next_page_token);

  const rowActions = (row: Job): RowAction[] => {
    const ids: JobActionId[] = [
      ...(can.write ? (['revise'] as const) : []),
      ...(can.approve && row.latest_state === 'submitted' ? (['approve'] as const) : []),
      ...(can.publish && row.latest_state === 'approved' ? (['publish'] as const) : []),
      ...(can.run && canRunJob(row) ? (['run'] as const) : []),
      ...(can.manage && (row.mode === 'central' || row.mode === 'local') && !row.paused_at ? (['pause'] as const) : []),
      ...(can.manage && row.paused_at ? (['resume'] as const) : []),
    ];
    return ids.map((id) => ({ id, label: L.action(id), ariaLabel: t('common.actionOn', { action: L.action(id), name: row.slug }) }));
  };

  // What publishing does to work that is already running, spelled out (drain, pause, Local handover: ADR 2.2 and 2.4).
  const publishNotes = (row: Job): string[] => [
    t('job.consequence.publish'),
    ...(row.paused_at ? [t('job.consequence.publishClearsPause')] : []),
  ];
  const ask = (row: Job, action: string) => {
    const target = [t('job.targetLine', { slug: row.slug, env: L.env(row.env) })];
    const base = { id: row.id, version: row.version };
    switch (action) {
      case 'revise':
        setEditor({ job: row });
        break;
      case 'approve':
        setSpec({ title: t('job.dialog.approve', { slug: row.slug }), target, revision: { jobId: row.id, revisionId: row.latest_revision_id, activeRevisionId: row.active_revision_id }, approving: true, confirmLabel: L.action('approve'), danger: false, confirm: true, build: (reason) => ({ kind: 'approveRevision', ...base, revisionId: row.latest_revision_id, reason }) });
        break;
      case 'publish':
        setSpec({ title: t('job.dialog.publish', { slug: row.slug }), target: [...target, ...publishNotes(row)], inFlightJobId: row.id, drain: { jobId: row.id, activeRevisionId: row.active_revision_id, local: row.mode === 'local' }, revision: { jobId: row.id, revisionId: row.latest_revision_id }, confirmLabel: L.action('publish'), danger: false, confirm: true, build: (reason) => ({ kind: 'publishRevision', ...base, revisionId: row.latest_revision_id, reason }) });
        break;
      case 'run':
        // The job row reports the latest revision; the run uses the active one. The dialog reads the active revision
        // when it may be a script (Manual values) and shows typed inputs for its manual parameters.
        setSpec({
          title: t('job.dialog.run', { slug: row.slug }), target: [...target, t('job.consequence.run')], confirmLabel: L.action('run'), danger: false, confirm: false,
          manualRun: row.active_revision_id && (row.latest_revision_id !== row.active_revision_id || row.task_kind === 'script') ? { jobId: row.id, revisionId: row.active_revision_id } : undefined,
          build: (reason, extra) => ({ kind: 'runJob', ...base, reason, arguments: extra?.arguments && Object.keys(extra.arguments).length > 0 ? extra.arguments : undefined }),
        });
        break;
      case 'resume':
        setSpec({ title: t('job.dialog.resume', { slug: row.slug }), target: [...target, t('job.consequence.resume')], confirmLabel: L.action('resume'), danger: false, confirm: true, build: (reason) => ({ kind: 'resumeJob', ...base, reason }) });
        break;
      default:
        setSpec({ title: t('job.dialog.pause', { slug: row.slug }), target: [...target, t('job.consequence.pause')], confirmLabel: L.action('pause'), danger: true, confirm: true, build: (reason) => ({ kind: 'pauseJob', ...base, reason }) });
    }
  };
  // Column cells read the latest handlers through a ref so the column definitions stay referentially stable.
  const handlers = useRef({ rowActions, ask });
  handlers.current = { rowActions, ask };
  const columns = useMemo<Columns<Job>>(() => [
    { id: 'slug', accessorKey: 'slug', header: L.column('slug') },
    { id: 'env', accessorKey: 'env', header: L.column('env'), cell: ({ getValue }: CellContext<Job>) => L.env(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'latest_state', accessorKey: 'latest_state', header: L.column('latest_state'), cell: ({ row, getValue }: CellContext<Job>) => (
      <span className="inline-flex flex-wrap items-center gap-1">
        <RevisionStateBadge state={String(getValue())} />
        {row.original.latest_approval_kind === 'self' && <Badge variant="warning">{t('job.selfApproved')}</Badge>}
      </span>
    ) },
    { id: 'task', accessorFn: (j: Job) => j.task_kind, header: L.column('task'), enableSorting: false, cell: ({ row }: CellContext<Job>) => (
      <span className="inline-flex flex-wrap items-center gap-1">
        {L.taskKind(row.original.task_kind ?? 'catalog')}
        {row.original.task_kind === 'script' && isRoot(row.original.run_as) && <RootBadge />}
      </span>
    ), meta: { hideOnMobile: true } },
    { id: 'mode', accessorKey: 'mode', header: L.column('mode'), cell: ({ getValue }: CellContext<Job>) => L.mode(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'schedule', accessorFn: (j: Job) => j.schedule ?? '', header: L.column('schedule'), cell: ({ row }: CellContext<Job>) => (row.original.schedule ? (row.original.timezone ? `${row.original.schedule} (${row.original.timezone})` : row.original.schedule) : t('common.notSet')), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Job>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.ask(row.original, a)} /> },
  ], [L, t]);

  return (
    <>
      <FilterProblems id="cronhub-jobs-filter-problems" problems={problems} labels={filterLabels} />
      <ListPage<Job>
        title={L.tab('jobs')}
        description={t('job.approvalHint')}
        headingLevel={2}
        searchValue={url.q}
        onSearchChange={(q) => setUrl({ q }, { replace: true })}
        searchDebounceMs={300}
        searchPlaceholder={t('filters.searchJobs')}
        filters={filters}
        onClearAllFilters={() => setUrl({ q: '', latest_state: '', mode: '', env: '', approval_kind: '', task_kind: '', run_as: '' })}
        primaryAction={<Button disabledReason={can.write ? undefined : t('job.requiresWrite')} onClick={() => setEditor({ job: null })}>{t('job.createAction')}</Button>}
        tableProps={{
          tableId: 'cronhub.jobs',
          data: jobs.data?.items ?? [],
          columns,
          isLoading: jobs.isLoading,
          error: problems.length > 0 ? null : jobs.error,
          filtered: Boolean(searchParam(url.q) || url.latest_state || url.mode || url.env || url.approval_kind || url.task_kind || url.run_as),
          onRetry: () => void jobs.refetch(),
          onRowClick: (row: Job) => go(jobPath(row.id)),
          getRowLabel: (row: Job) => row.slug,
          onCreate: can.write ? () => setEditor({ job: null }) : undefined,
          createLabel: t('job.createAction'),
          totalSize: jobs.data?.total_size,
          ...pagerProps(paging),
          ...pageSizeProps(url.page_size, setUrl),
          emptyTitle: t('job.emptyTitle'),
          emptyDescription: can.write ? t('job.emptyHint') : undefined,
        }}
      />
      <JobEditDialog open={editor !== null} job={editor?.job ?? null} onClose={() => setEditor(null)} />
      <ActionDialog spec={spec} onClose={() => setSpec(null)} />
    </>
  );
}
