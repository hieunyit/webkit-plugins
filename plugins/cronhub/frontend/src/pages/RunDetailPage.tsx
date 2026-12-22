import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ApiError, useAuth } from '@hieunyit/webkit-core';
import { DataRegion, DetailPage, DetailPageFallback, PageContainer } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { RunStatusBadge } from '../components/badges';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, findInPages } from '../lib/pages';
import { TAB_PATHS, useBackToList, useRouteParam } from '../lib/nav';

/** /cronhub/executions/:attemptId. The runs list is the only read model for executions today. */
export default function RunDetailPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const attemptId = useRouteParam('attemptId');
  const { can } = useCronHubPermissions(scopeId);
  const back = useBackToList(TAB_PATHS.executions);
  const runs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'run', scopeId, attemptId],
    enabled: !!scopeId && !!attemptId,
    // No single-execution endpoint yet: scan the scope's run pages for the attempt.
    queryFn: async () => (await findInPages((page_token) => api.GET('/cronhub/runs', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } }), (r) => r.attempt_id === attemptId)) ?? null,
  });
  const run = runs.data ?? undefined;
  // Log content is only requested with cronhub:logs and never placed in the URL.
  const logs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'logs', scopeId, attemptId],
    enabled: !!scopeId && can.logs && !!run,
    queryFn: () => api.GET('/cronhub/attempts/{id}/logs', { path: { id: attemptId }, query: { scope_id: scopeId } }),
  });
  if (!run) {
    const missing = runs.data === null || !scopeId ? new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } }) : runs.error;
    return <DetailPageFallback onBack={back} isLoading={runs.isLoading} error={missing} onRetry={() => void runs.refetch()} />;
  }
  return (
    <PageContainer className="space-y-4 px-6 py-6">
      <DetailPage title={run.slug} copyableId={run.attempt_id} onBack={back} backLabel={t('run.backToList')} statusBadge={<RunStatusBadge status={run.status} />}>
        <dl className="grid gap-2 text-sm sm:grid-cols-2">
          <div><dt className="font-medium">{L.column('runner_name')}</dt><dd>{run.runner_name}</dd></div>
          <div><dt className="font-medium">{L.column('trigger_kind')}</dt><dd>{L.trigger(run.trigger_kind)}</dd></div>
          <div><dt className="font-medium">{L.column('created_at')}</dt><dd>{L.dateTime(run.created_at)}</dd></div>
          <div><dt className="font-medium">{t('run.startedAt')}</dt><dd>{L.dateTime(run.started_at)}</dd></div>
          <div><dt className="font-medium">{t('run.finishedAt')}</dt><dd>{L.dateTime(run.finished_at)}</dd></div>
          <div><dt className="font-medium">{t('run.revision')}</dt><dd>{run.revision_id}</dd></div>
        </dl>
        {can.logs && (
          <section aria-labelledby="cronhub-run-log" className="space-y-2">
            <h2 id="cronhub-run-log" className="text-base font-semibold">{t('run.logs')}</h2>
            <DataRegion isLoading={logs.isLoading} error={logs.error} isEmpty={!logs.data?.output} onRetry={() => void logs.refetch()} emptyTitle={t('run.logsEmpty')}>
              {logs.data?.truncated && <p className="pb-2 text-sm">{t('run.logsTruncated')}</p>}
              {typeof logs.data?.exit_code === 'number' && <p className="pb-2 text-sm">{t('run.exitCode')}: {logs.data.exit_code}</p>}
              {logs.data?.output && <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4 text-xs">{logs.data.output}</pre>}
            </DataRegion>
          </section>
        )}
      </DetailPage>
    </PageContainer>
  );
}
