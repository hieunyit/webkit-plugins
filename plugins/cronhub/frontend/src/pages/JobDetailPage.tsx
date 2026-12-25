import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@hieunyit/webkit-core';
import { DetailPage, DetailPageFallback, PageContainer } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { CatalogRootTargets } from '../components/CatalogRootTargets';
import { LocalOwnersPanel } from '../components/LocalOwnersPanel';
import { RevisionHistory } from '../components/RevisionHistory';
import { RevisionStateBadge, RootBadge } from '../components/badges';
import { Digest } from '../components/Digest';
import { isNotFound } from '../lib/errors';
import { formatDuration } from '../lib/format';
import { formatMemory } from '../lib/memory';
import { useCronHubLabels } from '../lib/labels';
import { TAB_PATHS, useBackToList, useRouteParam } from '../lib/nav';
import { useScopeId } from '../lib/scope';
import { isRoot } from '../lib/scriptJobs';

const outsideScope = () => new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } });

/**
 * /cronhub/jobs/:jobId reads GET /cronhub/jobs/{id}. A job that is missing or outside the selected scope answers 404,
 * which DetailPageFallback shows as "not found" without a retry; any other failure keeps its retry.
 */
export default function JobDetailPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const jobId = useRouteParam('jobId');
  // Back returns to the list with its URL filters when the user came from it.
  const back = useBackToList(TAB_PATHS.jobs);
  const jobQuery = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'job', scopeId, jobId],
    enabled: !!scopeId && !!jobId,
    queryFn: () => api.GET('/cronhub/jobs/{id}', { path: { id: jobId }, query: { scope_id: scopeId } }),
  });
  const job = jobQuery.data;
  // The job shows its latest revision; for a catalog job that read says which targets run the entry as root (ADR 4.3).
  const catalog = !!job && (job.task_kind ?? 'catalog') === 'catalog';
  const latest = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, jobId, job?.latest_revision_id ?? ''],
    enabled: !!scopeId && catalog && !!job?.latest_revision_id,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: jobId, revision: job?.latest_revision_id ?? '' }, query: { scope_id: scopeId } }),
  });
  if (!job) {
    const failure = scopeId ? jobQuery.error : outsideScope();
    return <DetailPageFallback onBack={back} backLabel={t('job.backToList')} isLoading={jobQuery.isLoading} error={failure} onRetry={isNotFound(failure) ? undefined : () => void jobQuery.refetch()} />;
  }
  return (
    <PageContainer className="space-y-4 px-6 py-6">
      <DetailPage
        title={job.slug}
        copyableId={job.id}
        onBack={back}
        backLabel={t('job.backToList')}
        statusBadge={<RevisionStateBadge state={job.latest_state} />}
      >
        <dl className="grid gap-3 text-sm sm:grid-cols-2">
          <div><dt className="font-medium">{L.column('env')}</dt><dd>{L.env(job.env)}</dd></div>
          <div><dt className="font-medium">{L.column('mode')}</dt><dd>{L.mode(job.mode)}</dd></div>
          <div>
            <dt className="font-medium">{L.column('schedule')}</dt>
            <dd>{job.schedule ? (job.timezone ? `${job.schedule} (${job.timezone})` : job.schedule) : t('common.notSet')}</dd>
          </div>
          <div><dt className="font-medium">{t('job.taskKind')}</dt><dd>{L.taskKind(job.task_kind ?? 'catalog')}</dd></div>
          {job.task_kind === 'script' && (
            <>
              <div><dt className="font-medium">{t('job.script.runAs')}</dt><dd>{isRoot(job.run_as) ? <RootBadge /> : job.run_as}</dd></div>
              <div><dt className="font-medium">{t('job.memoryMax')}</dt><dd>{typeof job.memory_max === 'number' ? formatMemory(job.memory_max) : t('job.memoryDefault')}</dd></div>
              {job.script_digest && <div className="sm:col-span-2"><dt className="font-medium">{t('job.script.digest')}</dt><dd><Digest value={job.script_digest} full /></dd></div>}
            </>
          )}
          <div><dt className="font-medium">{t('job.maxRunMinutes')}</dt><dd>{formatDuration(job.max_run_seconds, t)}</dd></div>
          <div><dt className="font-medium">{t('job.concurrencyPolicy')}</dt><dd>{job.concurrency_policy === 'parallel' ? t('job.policyParallelCount', { count: job.max_parallel }) : t(`job.policyName.${job.concurrency_policy}`)}</dd></div>
          <div><dt className="font-medium">{t('job.targets')}</dt><dd>{job.target_ids.length}</dd></div>
          <div><dt className="font-medium">{L.column('created_at')}</dt><dd>{L.dateTime(job.created_at)}</dd></div>
          <div><dt className="font-medium">{t('job.version')}</dt><dd>{L.number(job.version)}</dd></div>
          <div><dt className="font-medium">{t('job.paused')}</dt><dd>{job.paused_at ? L.dateTime(job.paused_at, job.timezone) : L.yesNo(false)}</dd></div>
          {job.paused_at && (
            <div><dt className="font-medium">{t('job.pauseReason')}</dt><dd>{job.pause_reason || t('common.notSet')}</dd></div>
          )}
          {job.mode === 'local' && (
            <div><dt className="font-medium">{t('job.offlineMinutes')}</dt><dd>{job.offline_ttl_seconds ? Math.round(job.offline_ttl_seconds / 60) : t('common.notSet')}</dd></div>
          )}
        </dl>
        {catalog && latest.data && <CatalogRootTargets root={latest.data.root_target_ids ?? []} unreported={latest.data.root_unreported_target_ids ?? []} />}
        {job.mode === 'local' && <LocalOwnersPanel job={job} />}
        <RevisionHistory job={job} />
      </DetailPage>
    </PageContainer>
  );
}
