import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ApiError, useAuth } from '@hieunyit/webkit-core';
import { DetailPage, DetailPageFallback, PageContainer } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { RevisionHistory } from '../components/RevisionHistory';
import { RevisionStateBadge } from '../components/badges';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, findInPages } from '../lib/pages';
import { TAB_PATHS, useBackToList, useRouteParam } from '../lib/nav';

/** /cronhub/jobs/:jobId. The API has no single-job endpoint yet, so the job is read from the scope's job list. */
export default function JobDetailPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const jobId = useRouteParam('jobId');
  // Back returns to the list with its URL filters when the user came from it.
  const back = useBackToList(TAB_PATHS.jobs);
  const jobs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'job', scopeId, jobId],
    enabled: !!scopeId && !!jobId,
    // No single-job endpoint yet: scan the scope's job pages for the id.
    queryFn: async () => (await findInPages((page_token) => api.GET('/cronhub/jobs', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } }), (j) => j.id === jobId)) ?? null,
  });
  const job = jobs.data ?? undefined;
  if (!scopeId) return <DetailPageFallback onBack={back} isLoading={false} error={new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } })} />;
  if (!job) {
    const missing = jobs.data === null ? new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } }) : jobs.error;
    return <DetailPageFallback onBack={back} isLoading={jobs.isLoading} error={missing} onRetry={() => void jobs.refetch()} />;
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
          <div><dt className="font-medium">{t('job.targets')}</dt><dd>{job.target_ids.length}</dd></div>
          <div><dt className="font-medium">{t('job.paused')}</dt><dd>{job.paused_at ? L.dateTime(job.paused_at, job.timezone) : L.yesNo(false)}</dd></div>
        </dl>
        <RevisionHistory job={job} />
      </DetailPage>
    </PageContainer>
  );
}
