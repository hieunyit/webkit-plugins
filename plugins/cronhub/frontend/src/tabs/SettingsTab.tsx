import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button, Card, CardContent, CardHeader, CardTitle, DataRegion, Select } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { ActionDialog, type ActionSpec } from '../components/ActionDialog';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { formatDuration } from '../lib/format';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { useScopeId } from '../lib/scope';

// Longest offline validity a workspace can allow, in seconds: off, then 1, 2 and 4 hours (plan line 38 caps it at 4 h).
const OFFLINE_CHOICES = [0, 3600, 7200, 14400];
// Largest run maximum a revision may ask for, in seconds: 1 h up to the platform limit of 6 h (the default).
const RUN_CAP_CHOICES = [3600, 7200, 10800, 14400, 21600];
// The self_approval choices, from the loosest to the strictest.
const APPROVAL_CHOICES = ['allowed', 'forbidden_privileged', 'forbidden'] as const;

export default function SettingsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const { can } = useCronHubPermissions(scopeId);
  const [spec, setSpec] = useState<ActionSpec | null>(null);
  const [choice, setChoice] = useState('');
  const [offline, setOffline] = useState('');
  const [runCap, setRunCap] = useState('');
  const [approval, setApproval] = useState('');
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
  const approvalNow = data?.self_approval ?? 'allowed';
  const approvalNext = APPROVAL_CHOICES.find((value) => value === approval) ?? approvalNow;
  // Spelled out key by key so check:i18n sees every one.
  const approvalName = {
    allowed: t('settings.approvalOption_allowed'),
    forbidden_privileged: t('settings.approvalOption_forbidden_privileged'),
    forbidden: t('settings.approvalOption_forbidden'),
  };
  const approvalHelp = {
    allowed: t('settings.approvalHelp_allowed'),
    forbidden_privileged: t('settings.approvalHelp_forbidden_privileged'),
    forbidden: t('settings.approvalHelp_forbidden'),
  };
  const loosens = APPROVAL_CHOICES.indexOf(approvalNext) < APPROVAL_CHOICES.indexOf(approvalNow);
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
                      {t('job.catalogOption', { task: c.task_id, taskVersion: c.task_version, policy: c.policy_id, policyVersion: c.policy_version })}{c.drift ? ` · ${t('catalog.drift')}` : ''}
                    </option>
                  ))}
                </Select>
                <Button
                  disabled={!current}
                  onClick={() => current && setSpec({
                    title: t('settings.applyTitle'),
                    target: [
                      t('settings.currentLine', { value: data.catalog_id ? t('settings.currentValue', { task: data.catalog_id, taskVersion: data.catalog_version, policy: data.policy_id, policyVersion: data.policy_version }) : t('common.notSet') }),
                      t('settings.newLine', { value: t('job.catalogOption', { task: current.task_id, taskVersion: current.task_version, policy: current.policy_id, policyVersion: current.policy_version }) }),
                    ],
                    confirmLabel: t('settings.applyCatalog'),
                    danger: false,
                    confirm: true,
                    build: (reason) => ({
                      kind: 'updateSettings',
                      version: data.version,
                      body: { catalog_id: current.task_id, catalog_version: current.task_version, policy_id: current.policy_id, policy_version: current.policy_version, reason },
                    }),
                  })}
                >
                  {t('settings.applyCatalog')}
                </Button>
              </>
            )}
            <p className="text-sm text-[var(--wk-muted-fg)]">{t('settings.catalogHint')}</p>
            <h3 className="pt-2 font-medium">{t('settings.offlineTitle')}</h3>
            <p>
              {data.offline_max_seconds > 0
                ? t('settings.offlineOn', { minutes: Math.round(data.offline_max_seconds / 60) })
                : t('settings.offlineOff')}
            </p>
            {can.manage && (
              <>
                <Select aria-label={t('settings.offlineChoice')} value={offline || String(data.offline_max_seconds)} onChange={(e) => setOffline(e.target.value)}>
                  {OFFLINE_CHOICES.map((seconds) => (
                    <option key={seconds} value={String(seconds)}>
                      {seconds === 0 ? t('settings.offlineOption_off') : t('settings.offlineOption_minutes', { minutes: seconds / 60 })}
                    </option>
                  ))}
                </Select>
                <Button
                  disabled={!data.catalog_id || Number(offline || data.offline_max_seconds) === data.offline_max_seconds}
                  onClick={() => data.catalog_id && data.catalog_version && data.policy_id && data.policy_version && setSpec({
                    title: t('settings.offlineApplyTitle'),
                    target: [
                      t('settings.currentLine', { value: data.offline_max_seconds > 0 ? t('settings.offlineOption_minutes', { minutes: data.offline_max_seconds / 60 }) : t('settings.offlineOption_off') }),
                      t('settings.newLine', { value: Number(offline) > 0 ? t('settings.offlineOption_minutes', { minutes: Number(offline) / 60 }) : t('settings.offlineOption_off') }),
                      t('settings.offlineHint'),
                    ],
                    confirmLabel: t('settings.applyOffline'),
                    danger: Number(offline) < data.offline_max_seconds,
                    confirm: true,
                    build: (reason) => ({
                      kind: 'updateSettings',
                      version: data.version,
                      body: {
                        catalog_id: data.catalog_id ?? '', catalog_version: data.catalog_version ?? '', policy_id: data.policy_id ?? '', policy_version: data.policy_version ?? '',
                        offline_max_seconds: Number(offline), reason,
                      },
                    }),
                  })}
                >
                  {t('settings.applyOffline')}
                </Button>
                {!data.catalog_id && <p className="text-sm text-[var(--wk-muted-fg)]">{t('settings.needCatalog')}</p>}
              </>
            )}
            <h3 className="pt-2 font-medium">{t('settings.runCapTitle')}</h3>
            <p>{t('settings.runCapCurrent', { duration: formatDuration(data.max_run_cap_seconds, t) })}</p>
            {can.manage && (
              <>
                <Select aria-label={t('settings.runCapChoice')} value={runCap || String(data.max_run_cap_seconds)} onChange={(e) => setRunCap(e.target.value)}>
                  {[...new Set([...RUN_CAP_CHOICES, data.max_run_cap_seconds])].sort((a, b) => a - b).map((seconds) => (
                    <option key={seconds} value={String(seconds)}>{formatDuration(seconds, t)}</option>
                  ))}
                </Select>
                <Button
                  disabledReason={!data.catalog_id ? t('settings.needCatalog') : Number(runCap || data.max_run_cap_seconds) === data.max_run_cap_seconds ? t('settings.runCapUnchanged') : undefined}
                  onClick={() => data.catalog_id && data.catalog_version && data.policy_id && data.policy_version && setSpec({
                    title: t('settings.runCapApplyTitle'),
                    target: [
                      t('settings.currentLine', { value: formatDuration(data.max_run_cap_seconds, t) }),
                      t('settings.newLine', { value: formatDuration(Number(runCap), t) }),
                      t('settings.runCapHint'),
                      ...(Number(runCap) < data.max_run_cap_seconds ? [t('settings.runCapLowered')] : []),
                    ],
                    confirmLabel: t('settings.applyRunCap'),
                    danger: Number(runCap) < data.max_run_cap_seconds,
                    confirm: true,
                    build: (reason) => ({
                      kind: 'updateSettings',
                      version: data.version,
                      body: {
                        catalog_id: data.catalog_id ?? '', catalog_version: data.catalog_version ?? '', policy_id: data.policy_id ?? '', policy_version: data.policy_version ?? '',
                        max_run_cap_seconds: Number(runCap), reason,
                      },
                    }),
                  })}
                >
                  {t('settings.applyRunCap')}
                </Button>
              </>
            )}
            <p className="text-sm text-[var(--wk-muted-fg)]">{t('settings.runCapHint')}</p>
            <h3 className="pt-2 font-medium">{t('settings.approvalTitle')}</h3>
            <p>{t('settings.approvalCurrent', { value: approvalName[approvalNow] })}</p>
            <dl className="space-y-1 text-sm">
              {APPROVAL_CHOICES.map((value) => (
                <div key={value}>
                  <dt className="font-medium">{approvalName[value]}</dt>
                  <dd className="text-[var(--wk-muted-fg)]">{approvalHelp[value]}</dd>
                </div>
              ))}
            </dl>
            {can.manage && (
              <>
                <Select aria-label={t('settings.approvalChoice')} value={approvalNext} onChange={(e) => setApproval(e.target.value)}>
                  {APPROVAL_CHOICES.map((value) => <option key={value} value={value}>{approvalName[value]}</option>)}
                </Select>
                <Button
                  disabledReason={!data.catalog_id ? t('settings.needCatalog') : approvalNext === approvalNow ? t('settings.approvalUnchanged') : undefined}
                  onClick={() => data.catalog_id && data.catalog_version && data.policy_id && data.policy_version && setSpec({
                    title: t('settings.approvalApplyTitle'),
                    target: [
                      t('settings.currentLine', { value: approvalName[approvalNow] }),
                      t('settings.newLine', { value: approvalName[approvalNext] }),
                      approvalHelp[approvalNext],
                      ...(loosens ? [t('settings.approvalLoosened')] : []),
                    ],
                    confirmLabel: t('settings.applyApproval'),
                    danger: loosens,
                    confirm: true,
                    build: (reason) => ({
                      kind: 'updateSettings',
                      version: data.version,
                      body: {
                        catalog_id: data.catalog_id ?? '', catalog_version: data.catalog_version ?? '', policy_id: data.policy_id ?? '', policy_version: data.policy_version ?? '',
                        self_approval: approvalNext, reason,
                      },
                    }),
                  })}
                >
                  {t('settings.applyApproval')}
                </Button>
              </>
            )}
            <p className="text-sm text-[var(--wk-muted-fg)]">{t('settings.approvalNote')}</p>
            <ActionDialog spec={spec} onClose={() => setSpec(null)} />
          </CardContent>
        </Card>
      )}
    </DataRegion>
  );
}
