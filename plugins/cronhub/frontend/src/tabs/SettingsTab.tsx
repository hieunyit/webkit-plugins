import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button, Card, CardContent, CardHeader, CardTitle, DataRegion, Input, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';

export default function SettingsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [choice, setChoice] = useState('');
  const settings = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'settings', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/settings', { query: { scope_id: scopeId } }),
  });
  const catalog = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'catalog', scopeId],
    enabled: !!scopeId,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/catalog', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const choices = uniqueTaskPolicies(catalog.data ?? []);
  const current = choices.find((x) => taskPolicyKey(x) === choice) ?? choices[0];
  const data = settings.data;
  return (
    <DataRegion isLoading={settings.isLoading} error={settings.error} isEmpty={false} onRetry={() => void settings.refetch()}>
      {data && (
        <Card>
          <CardHeader><CardTitle>{L.tab('settings')}</CardTitle></CardHeader>
          <CardContent className="space-y-3">
            <p>
              {t('settings.current')}: {data.catalog_id
                ? t('settings.currentValue', { task: data.catalog_id, taskVersion: data.catalog_version, policy: data.policy_id, policyVersion: data.policy_version })
                : t('common.notSet')}
            </p>
            {can.manage && (
              <>
                <Select aria-label={t('settings.catalogChoice')} value={choice || (current ? taskPolicyKey(current) : '')} onChange={(e) => setChoice(e.target.value)}>
                  <option value="">{t('settings.catalogChoice')}</option>
                  {choices.map((c) => (
                    <option key={taskPolicyKey(c)} value={taskPolicyKey(c)}>
                      {t('job.catalogOption', { task: c.task_id, taskVersion: c.task_version, policy: c.policy_id, policyVersion: c.policy_version })}
                    </option>
                  ))}
                </Select>
                <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />
                <Button
                  disabled={runner.isPending || !current}
                  onClick={() => current && runner.run({
                    kind: 'updateSettings',
                    version: data.version,
                    body: { catalog_id: current.task_id, catalog_version: current.task_version, policy_id: current.policy_id, policy_version: current.policy_version, reason: runner.reason },
                  })}
                >
                  {t('settings.applyCatalog')}
                </Button>
              </>
            )}
            <p className="text-sm text-[var(--wk-muted-fg)]">{t('settings.catalogHint')}</p>
            {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
          </CardContent>
        </Card>
      )}
    </DataRegion>
  );
}
