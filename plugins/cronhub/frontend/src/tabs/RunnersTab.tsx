import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button, Card, CardContent, CardHeader, CardTitle, DataRegion, Input, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Runner } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { useCronHubLabels } from '../lib/labels';
import { RowsTable } from '../components/RowsTable';

export default function RunnersTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { api: coreApi, scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [name, setName] = useState('');
  const [env, setEnv] = useState('dev');
  const [sa, setSa] = useState('');
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runners', { query: { scope_id: scopeId } }),
  });
  const serviceAccounts = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'service-accounts', scopeId],
    enabled: !!scopeId && can.manage,
    queryFn: () => coreApi.GET('/service-accounts', { query: { page_size: 200 } }),
  });
  const act = (row: Runner, action: string) => {
    const base = { id: row.id, version: row.version, reason: runner.reason };
    if (action === 'disable') runner.run({ kind: 'disableRunner', ...base });
    else if (action === 'revoke') runner.run({ kind: 'revokeRunner', ...base });
    else runner.run({ kind: 'reenrollRunner', ...base });
  };
  return (
    <Card>
      <CardHeader><CardTitle>{L.tab('runners')}</CardTitle></CardHeader>
      <CardContent className="space-y-4">
        {can.manage && (
          <>
            <div className="grid gap-2 sm:grid-cols-4">
              <Input aria-label={t('runner.name')} placeholder={t('runner.name')} value={name} onChange={(e) => setName(e.target.value)} />
              <Select aria-label={t('runner.serviceAccount')} value={sa} onChange={(e) => setSa(e.target.value)}>
                <option value="">{t('runner.serviceAccount')}</option>
                {(serviceAccounts.data?.items ?? []).map((item: { id: string; name: string }) => <option key={item.id} value={item.id}>{item.name}</option>)}
              </Select>
              <Select aria-label={t('columns.env')} value={env} onChange={(e) => setEnv(e.target.value)}>
                <option value="dev">{L.env('dev')}</option>
                <option value="staging">{L.env('staging')}</option>
                <option value="prod">{L.env('prod')}</option>
              </Select>
              <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />
            </div>
            <Button disabled={runner.isPending || !name || !sa} onClick={() => runner.run({ kind: 'registerRunner', body: { name, env, service_account_id: sa, reason: runner.reason } })}>
              {t('runner.register')}
            </Button>
          </>
        )}
        {runner.token && (
          <Card className="border-[var(--wk-warning)]">
            <CardContent className="space-y-2 py-4">
              <strong>{t('runner.oneTimeToken')}</strong>
              <Input readOnly value={runner.token} />
              <p className="text-sm">{t('runner.tokenWarning')}</p>
            </CardContent>
          </Card>
        )}
        <DataRegion isLoading={runners.isLoading} error={runners.error} isEmpty={false} onRetry={() => void runners.refetch()}>
          <RowsTable
            items={runners.data?.items ?? []}
            columns={['name', 'env', 'enabled', 'last_seen_at']}
            rowKey={(r) => r.id}
            actions={() => (can.manage ? ['disable', 'revoke', 'reenroll'] : [])}
            onAction={act}
          />
        </DataRegion>
        {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
      </CardContent>
    </Card>
  );
}
