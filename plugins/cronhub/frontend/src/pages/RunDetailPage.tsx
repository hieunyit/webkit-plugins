import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ApiError, useAuth } from '@hieunyit/webkit-core';
import { Badge, DataRegion, DetailPage, DetailPageFallback, PageContainer } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useCronHubLabels } from '../lib/labels';
import { TAB_PATHS, useCronHubNavigate, useRouteParam } from '../lib/nav';

/** /cronhub/executions/:attemptId. The runs list is the only read model for executions today. */
export default function RunDetailPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const attemptId = useRouteParam('attemptId');
  const { can } = useCronHubPermissions(scopeId);
  const back = () => go(TAB_PATHS.executions);
  const runs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runs', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runs', { query: { scope_id: scopeId } }),
  });
  const run = runs.data?.items.find((r) => r.attempt_id === attemptId);
  // Log content is only requested with cronhub:logs and never placed in the URL.
  const logs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'logs', scopeId, attemptId],
    enabled: !!scopeId && can.logs && !!run,
    queryFn: () => api.GET('/cronhub/attempts/{id}/logs', { path: { id: attemptId }, query: { scope_id: scopeId } }),
  });
  if (!run) {
    const missing = runs.data || !scopeId ? new ApiError({ status: 404, problem: { type: 'about:blank', title: 'not_found', status: 404, code: 'not_found' } }) : runs.error;
    return <DetailPageFallback onBack={back} isLoading={runs.isLoading} error={missing} onRetry={() => void runs.refetch()} />;
  }
  return (
    <PageContainer className="space-y-4 px-6 py-6">
      <DetailPage title={run.slug} copyableId={run.attempt_id} onBack={back} backLabel={t('run.backToList')} statusBadge={<Badge>{L.status(run.status)}</Badge>}>
        <dl className="grid gap-2 text-sm sm:grid-cols-2">
          <div><dt className="font-medium">{L.column('runner_name')}</dt><dd>{run.runner_name}</dd></div>
          <div><dt className="font-medium">{L.column('trigger_kind')}</dt><dd>{L.trigger(run.trigger_kind)}</dd></div>
          <div><dt className="font-medium">{L.column('created_at')}</dt><dd>{L.dateTime(run.created_at)}</dd></div>
        </dl>
        {can.logs && (
          <section aria-labelledby="cronhub-run-log" className="space-y-2">
            <h2 id="cronhub-run-log" className="text-base font-semibold">{t('run.logs')}</h2>
            <DataRegion isLoading={logs.isLoading} error={logs.error} isEmpty={!logs.data?.output} onRetry={() => void logs.refetch()} emptyTitle={t('run.logsEmpty')}>
              {logs.data?.output && <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4 text-xs">{logs.data.output}</pre>}
            </DataRegion>
          </section>
        )}
      </DetailPage>
    </PageContainer>
  );
}
