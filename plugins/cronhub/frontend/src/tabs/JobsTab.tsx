import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { PAGE_SIZE_FIELD, PAGE_TOKEN_FIELD, pageSizeProps, pagerProps, useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { Button, ListPage } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { RevisionStateBadge } from '../components/badges';
import { JobEditDialog } from '../components/JobEditDialog';
import { RowActions, type RowAction } from '../components/RowActions';
import type { CellContext, Columns } from '../lib/columns';
import { useCronHubLabels } from '../lib/labels';
import { jobPath, useCronHubNavigate } from '../lib/nav';

// Page cursor and size live in the URL so a list position can be shared and survives back/forward.
// The API filters nothing server-side yet (only page_size/page_token/include_total), so the list has no search or
// filters: client-side filtering of one page would silently hide matching rows on other pages.
const URL_SPEC = { page_token: PAGE_TOKEN_FIELD, page_size: PAGE_SIZE_FIELD } as const;

type JobActionId = 'revise' | 'approve' | 'publish' | 'run' | 'pause';

export default function JobsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [editor, setEditor] = useState<{ job: Job | null } | null>(null);
  const [spec, setSpec] = useState<ActionSpec | null>(null);

  const jobs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'jobs', scopeId, url.page_size, url.page_token],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs', { query: { scope_id: scopeId, page_size: Number(url.page_size), page_token: url.page_token || undefined, include_total: true } }),
  });
  const paging = useUrlPagination(url.page_token, setUrl, jobs.data?.next_page_token);

  const rowActions = (row: Job): RowAction[] => {
    const ids: JobActionId[] = [
      ...(can.write ? (['revise'] as const) : []),
      ...(can.approve && row.latest_state === 'submitted' ? (['approve'] as const) : []),
      ...(can.publish && row.latest_state === 'approved' ? (['publish'] as const) : []),
      ...(can.run && row.latest_state === 'published' && row.mode === 'manual' ? (['run'] as const) : []),
      ...(can.manage && row.mode === 'central' ? (['pause'] as const) : []),
    ];
    return ids.map((id) => ({ id, label: L.action(id), ariaLabel: t('common.actionOn', { action: L.action(id), name: row.slug }) }));
  };

  const ask = (row: Job, action: string) => {
    const target = [t('job.targetLine', { slug: row.slug, env: L.env(row.env) })];
    const base = { id: row.id, version: row.version };
    switch (action) {
      case 'revise':
        setEditor({ job: row });
        break;
      case 'approve':
        setSpec({ title: t('job.dialog.approve', { slug: row.slug }), target, revision: { jobId: row.id, revisionId: row.latest_revision_id }, confirmLabel: L.action('approve'), danger: false, confirm: true, build: (reason) => ({ kind: 'approveRevision', ...base, revisionId: row.latest_revision_id, reason }) });
        break;
      case 'publish':
        setSpec({ title: t('job.dialog.publish', { slug: row.slug }), target: [...target, t('job.consequence.publish')], revision: { jobId: row.id, revisionId: row.latest_revision_id }, confirmLabel: L.action('publish'), danger: false, confirm: true, build: (reason) => ({ kind: 'publishRevision', ...base, revisionId: row.latest_revision_id, reason }) });
        break;
      case 'run':
        setSpec({ title: t('job.dialog.run', { slug: row.slug }), target: [...target, t('job.consequence.run')], confirmLabel: L.action('run'), danger: false, confirm: false, build: (reason) => ({ kind: 'runJob', ...base, reason }) });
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
    { id: 'latest_state', accessorKey: 'latest_state', header: L.column('latest_state'), cell: ({ getValue }: CellContext<Job>) => <RevisionStateBadge state={String(getValue())} /> },
    { id: 'mode', accessorKey: 'mode', header: L.column('mode'), cell: ({ getValue }: CellContext<Job>) => L.mode(String(getValue())), meta: { hideOnMobile: true } },
    { id: 'schedule', accessorFn: (j: Job) => j.schedule ?? '', header: L.column('schedule'), cell: ({ row }: CellContext<Job>) => (row.original.schedule ? (row.original.timezone ? `${row.original.schedule} (${row.original.timezone})` : row.original.schedule) : t('common.notSet')), meta: { hideOnMobile: true } },
    { id: 'actions', header: t('common.actions'), enableSorting: false, cell: ({ row }: CellContext<Job>) => <RowActions actions={handlers.current.rowActions(row.original)} onAction={(a) => handlers.current.ask(row.original, a)} /> },
  ], [L, t]);

  return (
    <>
      <ListPage<Job>
        title={L.tab('jobs')}
        description={t('job.approvalHint')}
        headingLevel={2}
        primaryAction={<Button disabledReason={can.write ? undefined : t('job.requiresWrite')} onClick={() => setEditor({ job: null })}>{t('job.createAction')}</Button>}
        tableProps={{
          tableId: 'cronhub.jobs',
          data: jobs.data?.items ?? [],
          columns,
          isLoading: jobs.isLoading,
          error: jobs.error,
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
