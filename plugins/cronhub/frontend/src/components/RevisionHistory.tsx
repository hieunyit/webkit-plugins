import { useMemo, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Badge, Card, CardContent, CardHeader, CardTitle, DataTable, Select } from '@hieunyit/webkit-ui';
import { useLocalPagination } from '@hieunyit/webkit-app';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job, type JobRevision } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from './ActionDialog';
import type { CellContext, Columns } from '../lib/columns';
import { useCronHubLabels } from '../lib/labels';
import { RevisionStateBadge, RootBadge } from './badges';
import { RevisionDiff } from './RevisionDiff';
import { useRunnerNames } from '../hooks/useRunnerNames';
import { diffRevisions } from '../lib/diff';
import { RowActions } from './RowActions';
import { useScopeId } from '../lib/scope';

/** Immutable revision history of a job: older revisions are read-only; rollback creates a new revision. */
export function RevisionHistory({ job }: { job: Job }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const [compareId, setCompareId] = useState('');
  const [pageToken, setPageToken] = useState('');
  const revisions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revisions', scopeId, job.id, pageToken],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions', { path: { id: job.id }, query: { scope_id: scopeId, page_size: 20, page_token: pageToken || undefined, include_total: true } }),
  });
  const paging = useLocalPagination(pageToken, setPageToken, revisions.data?.next_page_token);
  // The active revision may sit on another page, so read it directly by id (immutable, safe to cache).
  const activeQuery = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, job.id, job.active_revision_id],
    enabled: !!scopeId && !!job.active_revision_id,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: job.id, revision: job.active_revision_id ?? '' }, query: { scope_id: scopeId } }),
  });
  const items: JobRevision[] = useMemo(() => revisions.data?.items ?? [], [revisions.data]);
  const selected = items.find((r) => r.id === compareId);
  const active = activeQuery.data;
  const runners = useRunnerNames(false);
  const [preparing, setPreparing] = useState(false);
  const busy = useRef(false);
  const rollback = async (row: JobRevision) => {
    if (busy.current) return; // a second click while the names load must not open a second dialog
    busy.current = true;
    setPreparing(true);
    try {
      await prepareRollback(row);
    } finally {
      busy.current = false;
      setPreparing(false);
    }
  };
  const prepareRollback = async (row: JobRevision) => {
    // The change lines are built once, so runner names are read first (cached after the first read) instead of being frozen as "loading".
    const runner = active && diffRevisions(row, active).some((c) => c.field === 'target_ids') ? await runners.load() : runners.name;
    setSpec({
      title: t('job.dialog.rollback', { slug: job.slug, number: row.revision_number }),
      target: [
        t('job.targetLine', { slug: job.slug, env: L.env(job.env) }),
        t('job.consequence.rollback', { number: row.revision_number }),
        ...(active ? diffRevisions(row, active, { runner }).map((c) => t('job.diffChange', { field: L.jobField(c.field), from: c.to || t('common.notSet'), to: c.from || t('common.notSet') })) : []),
      ],
      revision: { jobId: job.id, revisionId: row.id },
      confirmLabel: L.action('rollback'),
      danger: true,
      confirm: true,
      build: (reason) => ({ kind: 'rollbackRevision', id: job.id, version: job.version, revisionId: row.id, reason }),
    });
  };
  const handlers = useRef({ rollback });
  handlers.current = { rollback };
  const columns = useMemo<Columns<JobRevision>>(() => [
    { id: 'revision_number', accessorKey: 'revision_number', header: L.column('revision_number') },
    { id: 'state', accessorKey: 'state', header: L.column('state'), cell: ({ row, getValue }: CellContext<JobRevision>) => (
      <span className="inline-flex flex-wrap items-center gap-1">
        <RevisionStateBadge state={String(getValue())} />
        {row.original.approval_kind === 'self' && <Badge variant="warning">{t('job.selfApproved')}</Badge>}
        {row.original.script_author_approved && <Badge variant="warning">{t('job.scriptAuthorApproved')}</Badge>}
        {(row.original.root_target_ids?.length ?? 0) > 0 && <RootBadge />}
      </span>
    ) },
    { id: 'active', accessorKey: 'active', header: L.column('active'), cell: ({ getValue }: CellContext<JobRevision>) => (getValue() ? <Badge dot variant="success">{L.yesNo(true)}</Badge> : L.yesNo(false)) },
    { id: 'created_at', accessorKey: 'created_at', header: L.column('created_at'), cell: ({ getValue }: CellContext<JobRevision>) => L.dateTime(String(getValue())), meta: { hideOnMobile: true } },
    {
      id: 'actions', header: t('common.actions'), enableSorting: false,
      cell: ({ row }: CellContext<JobRevision>) => (
        <RowActions
          actions={can.publish && !row.original.active ? [{ id: 'rollback', label: L.action('rollback'), disabled: preparing, ariaLabel: t('common.actionOn', { action: L.action('rollback'), name: t('job.revisionOption', { number: row.original.revision_number, state: L.revisionState(row.original.state) }) }) }] : []}
          onAction={() => void handlers.current.rollback(row.original)}
        />
      ),
    },
  ], [L, t, can.publish, preparing]);
  return (
    <Card>
      <CardHeader><CardTitle>{t('job.revisionHistory', { slug: job.slug })}</CardTitle></CardHeader>
      <CardContent className="space-y-3">
        <p className="text-sm text-[var(--wk-muted-fg)]">{t('job.revisionsImmutable')}</p>
        <DataTable<JobRevision>
          tableId="cronhub.revisions"
          data={items}
          columns={columns}
          isLoading={revisions.isLoading}
          error={revisions.error}
          onRetry={() => void revisions.refetch()}
          emptyTitle={t('job.noRevisions')}
          totalSize={revisions.data?.total_size}
          {...paging}
          getRowLabel={(r) => t('job.revisionOption', { number: r.revision_number, state: L.revisionState(r.state) })}
        />
        {items.length > 0 && (
          <label className="grid max-w-sm gap-1 text-sm font-medium">
            {t('job.compareRevision')}
            <Select value={compareId} onChange={(e) => setCompareId(e.target.value)}>
              <option value="">{t('job.compareRevision')}</option>
              {items.filter((r) => !r.active).map((r) => <option key={r.id} value={r.id}>{t('job.revisionOption', { number: r.revision_number, state: L.revisionState(r.state) })}</option>)}
            </Select>
          </label>
        )}
        {selected && active && <RevisionDiff selected={selected} active={active} />}
        {selected && !active && <p className="text-sm">{t('job.noActiveRevision')}</p>}
        <ActionDialog spec={spec} onClose={() => setSpec(null)} />
      </CardContent>
    </Card>
  );
}
