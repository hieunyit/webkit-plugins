import { useQuery } from '@tanstack/react-query';
import { Card, CardContent, CardHeader, CardTitle, DataRegion } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubLabels } from '../lib/labels';

export default function DashboardTab() {
  const api = useCronHubApi();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const L = useCronHubLabels();
  const dashboard = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'dashboard', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/dashboard', { query: { scope_id: scopeId } }),
  });
  const data = dashboard.data;
  return (
    <DataRegion isLoading={dashboard.isLoading} error={dashboard.error} isEmpty={false} onRetry={() => void dashboard.refetch()}>
      {data && (
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {([
            ['jobs', L.number(data.jobs)],
            ['runners', L.number(data.runners)],
            ['queued', L.number(data.queued)],
            ['running', L.number(data.running)],
            ['failed', L.number(data.failed)],
            ['succeeded', L.number(data.succeeded)],
            ['scheduler_checked_at', L.dateTime(data.scheduler_checked_at)],
          ] as const).map(([key, value]) => (
            <Card key={key}>
              <CardHeader><CardTitle>{L.dashboard(key)}</CardTitle></CardHeader>
              <CardContent className="text-3xl font-semibold">{value}</CardContent>
            </Card>
          ))}
        </div>
      )}
    </DataRegion>
  );
}
