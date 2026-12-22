import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button, Card, CardContent, CardHeader, CardTitle, DataRegion, Input, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubPermissions } from '../api/usePermissions';
import { useActionRunner } from '../hooks/useActionRunner';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { defaultTimeZone } from '../lib/format';
import { useCronHubLabels } from '../lib/labels';
import { jobPath, useCronHubNavigate } from '../lib/nav';
import { RowsTable } from '../components/RowsTable';

export default function JobsTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const { scope } = useAuth();
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const runner = useActionRunner();
  const [slug, setSlug] = useState('');
  const [env, setEnv] = useState('dev');
  const [choice, setChoice] = useState('');
  const [mode, setMode] = useState('manual');
  const [targets, setTargets] = useState<string[]>([]);
  const [schedule, setSchedule] = useState('');
  const [timezone, setTimezone] = useState(() => defaultTimeZone());
  const [editing, setEditing] = useState<Job | null>(null);

  const jobs = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'jobs', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs', { query: { scope_id: scopeId } }),
  });
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/runners', { query: { scope_id: scopeId } }),
  });
  const catalog = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'catalog', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/catalog', { query: { scope_id: scopeId } }),
  });
  const choices = uniqueTaskPolicies(catalog.data?.items ?? []);
  const picked = choices.find((x) => taskPolicyKey(x) === choice);
  const runnerItems = runners.data?.items ?? [];

  const edit = (row: Job) => {
    setEditing(row);
    setSlug(row.slug);
    setChoice(taskPolicyKey({ task_id: row.catalog_id, task_version: row.catalog_version, policy_id: row.policy_id, policy_version: row.policy_version }));
    setMode(row.mode);
    setTargets(row.target_ids);
    setSchedule(row.schedule ?? '');
    setTimezone(row.timezone || defaultTimeZone());
  };
  const submit = () => {
    if (!picked) return;
    const central = mode === 'central';
    const body = {
      catalog_id: picked.task_id, catalog_version: picked.task_version, policy_id: picked.policy_id, policy_version: picked.policy_version,
      mode, target_ids: targets,
      // The time zone applies to central schedules only; other modes never send one.
      schedule: central ? schedule || undefined : undefined,
      timezone: central ? timezone : undefined,
      reason: runner.reason,
    };
    if (editing) runner.run({ kind: 'reviseJob', id: editing.id, version: editing.version, body });
    else runner.run({ kind: 'createJob', body: { ...body, slug, env } });
  };
  const rowActions = (row: Job) => [
    'history',
    ...(can.write ? ['revise'] : []),
    ...(can.approve && row.latest_state === 'submitted' ? ['approve'] : []),
    ...(can.publish && row.latest_state === 'approved' ? ['publish'] : []),
    ...(can.run && row.latest_state === 'published' && row.mode === 'manual' ? ['run'] : []),
    ...(can.manage && row.mode === 'central' ? ['pause'] : []),
  ];
  const onAction = (row: Job, action: string) => {
    const base = { id: row.id, version: row.version, reason: runner.reason };
    if (action === 'history') go(jobPath(row.id));
    else if (action === 'revise') edit(row);
    else if (action === 'approve') runner.run({ kind: 'approveRevision', ...base, revisionId: row.latest_revision_id });
    else if (action === 'publish') runner.run({ kind: 'publishRevision', ...base, revisionId: row.latest_revision_id });
    else if (action === 'run') runner.run({ kind: 'runJob', ...base });
    else runner.run({ kind: 'pauseJob', ...base });
  };

  return (
    <Card>
      <CardHeader><CardTitle>{L.tab('jobs')}</CardTitle></CardHeader>
      <CardContent className="space-y-4">
        {(can.write || can.publish) && (
          <>
            {can.write && (
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                <Input aria-label={t('job.slug')} placeholder={t('job.slug')} value={slug} onChange={(e) => setSlug(e.target.value)} />
                <Select aria-label={t('job.taskPolicy')} value={choice} onChange={(e) => setChoice(e.target.value)}>
                  <option value="">{t('job.taskPolicy')}</option>
                  {choices.map((x) => (
                    <option key={taskPolicyKey(x)} value={taskPolicyKey(x)}>
                      {t('job.catalogOption', { task: x.task_id, taskVersion: x.task_version, policy: x.policy_id, policyVersion: x.policy_version })}
                    </option>
                  ))}
                </Select>
                <Select aria-label={t('columns.mode')} value={mode} onChange={(e) => setMode(e.target.value)}>
                  <option value="manual">{L.mode('manual')}</option>
                  <option value="central">{L.mode('central')}</option>
                </Select>
                <Select aria-label={t('job.targets')} multiple size={Math.min(5, Math.max(2, runnerItems.length))} value={targets} onChange={(e) => setTargets(Array.from(e.target.selectedOptions, (o) => o.value))}>
                  {runnerItems.filter((x) => x.enabled && !x.revoked_at).map((x) => (
                    <option key={x.id} value={x.id}>{t('job.runnerOption', { name: x.name, env: L.env(x.env) })}</option>
                  ))}
                </Select>
                <Input aria-label={t('job.schedule')} placeholder={t('job.schedule')} value={schedule} onChange={(e) => setSchedule(e.target.value)} />
                {mode === 'central' && <Input aria-label={t('job.timezone')} placeholder={t('job.timezone')} value={timezone} onChange={(e) => setTimezone(e.target.value)} />}
              </div>
            )}
            <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={runner.reason} onChange={(e) => runner.setReason(e.target.value)} />
            {can.write && (
              <div className="flex gap-2">
                <Button disabled={runner.isPending || (!editing && !slug) || !picked || targets.length === 0 || (mode === 'central' && (!schedule || !timezone))} onClick={submit}>
                  {t(editing ? 'job.createRevision' : 'job.createDraft')}
                </Button>
                {editing && <Button variant="outline" onClick={() => setEditing(null)}>{t('common.cancelEdit')}</Button>}
              </div>
            )}
          </>
        )}
        <DataRegion isLoading={jobs.isLoading} error={jobs.error} isEmpty={false} onRetry={() => void jobs.refetch()}>
          <RowsTable items={jobs.data?.items ?? []} columns={['slug', 'env', 'latest_state', 'mode', 'schedule']} rowKey={(r) => r.id} actions={rowActions} onAction={onAction} />
        </DataRegion>
        <p className="text-sm text-[var(--wk-muted-fg)]">{t('job.approvalHint')}</p>
        {runner.output && <p role="status" className="text-sm">{runner.output}</p>}
      </CardContent>
    </Card>
  );
}
