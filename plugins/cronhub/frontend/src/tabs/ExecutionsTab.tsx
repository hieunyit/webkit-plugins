import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Card, CardContent, CardHeader, CardTitle, DataRegion, Input } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Run } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { useCronHubLabels } from '../lib/labels';
import { executionPath, useCronHubNavigate } from '../lib/nav';
import { RowsTable } from '../components/RowsTable';

export default function ExecutionsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const runs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runs', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runs', { query: { scope_id: scopeId } }),
  });
  const actions = (row: Run) => [
    ...(can.cancel && ['queued', 'running'].includes(row.status) ? ['cancel'] : []),
    'open',
  ];
  return (
    <Card>
      <CardHeader><CardTitle>{L.tab('executions')}</CardTitle></CardHeader>
      <CardContent className="space-y-4">
        {can.cancel && <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />}
        <DataRegion isLoading={runs.isLoading} error={runs.error} isEmpty={false} onRetry={() => void runs.refetch()}>
          <RowsTable
            items={runs.data?.items ?? []}
            columns={['slug', 'runner_name', 'status', 'trigger_kind', 'created_at']}
            rowKey={(r) => r.attempt_id}
            actions={actions}
            onAction={(row, action) => (action === 'open' ? go(executionPath(row.attempt_id)) : runner.run({ kind: 'cancelAttempt', id: row.attempt_id, version: row.version, reason: runner.reason }))}
          />
        </DataRegion>
        {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
      </CardContent>
    </Card>
  );
}
