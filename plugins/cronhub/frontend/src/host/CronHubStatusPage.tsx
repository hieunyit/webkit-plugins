import React, { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle, DataRegion, Input, PageContainer, PageHeader, Select } from '@hieunyit/webkit-ui';
import { useAuth } from '@hieunyit/webkit-core';
import { useCronHubLabels } from '../lib/labels';
import { defaultTimeZone } from '../lib/format';
import { performAction, type CronHubAction } from '../api/actions';
import { useCronHubApi } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { useCronHubPermissions } from '../api/usePermissions';

type Tab = 'dashboard' | 'runners' | 'jobs' | 'runs' | 'settings';
const tabs: Tab[] = ['dashboard', 'runners', 'jobs', 'runs', 'settings'];

export default function CronHubStatusPage() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { api: coreApi, scope, setScope } = useAuth();
  const initial = location.pathname.split('/')[2] as Tab | undefined;
  const [tab, setTab] = useState<Tab>(tabs.includes(initial as Tab) ? initial as Tab : 'dashboard');
  const scopeId = scope ?? '';
  const { can } = useCronHubPermissions(scopeId);
  const { write: canWrite, publish: canPublish, approve: canApprove, manage: canManage, cancel: canCancel, run: canRun, logs: canReadLogs } = can;
  const [reason, setReason] = useState('');
  const [name, setName] = useState('');
  const [env, setEnv] = useState('dev');
  const [sa, setSa] = useState('');
  const [slug, setSlug] = useState('');
  const [editingJobId, setEditingJobId] = useState('');
  const [selectedJobId, setSelectedJobId] = useState('');
  const [compareRevisionId, setCompareRevisionId] = useState('');
  const [catalog, setCatalog] = useState('');
  const [editorChoice, setEditorChoice] = useState('');
  const [settingsChoice, setSettingsChoice] = useState('');
  const [taskVersion, setTaskVersion] = useState('');
  const [policy, setPolicy] = useState('');
  const [policyVersion, setPolicyVersion] = useState('');
  const [targets, setTargets] = useState('');
  const [mode, setMode] = useState('manual');
  const [schedule, setSchedule] = useState('');
  const [timezone, setTimezone] = useState(() => defaultTimeZone());
  const [token, setToken] = useState('');
  const [output, setOutput] = useState('');
  const [selectedAttempt, setSelectedAttempt] = useState('');

  useEffect(() => { setToken(''); mutate.reset(); }, [tab, scopeId]);
  useEffect(() => () => { setToken(''); mutate.reset(); }, []);

  useEffect(() => {
    const syncRoute = () => {
      const part = location.pathname.split('/')[2] as Tab | undefined;
      setTab(part && tabs.includes(part) ? part : 'dashboard');
    };
    addEventListener('popstate', syncRoute);
    return () => removeEventListener('popstate', syncRoute);
  }, []);

  const groups = useQuery({ queryKey: ['cronhub', 'groups'], queryFn: () => coreApi.GET('/groups') });
  const serviceAccounts = useQuery({ queryKey: ['cronhub', 'service-accounts', scopeId], enabled: !!scopeId && canManage, queryFn: () => coreApi.GET('/service-accounts', { query: { page_size: 200 } }) });
  const dashboard = useQuery({ queryKey: ['cronhub', 'dashboard', scopeId], enabled: !!scopeId && tab === 'dashboard', queryFn: () => api.GET('/cronhub/dashboard', { query: { scope_id: scopeId } }) });
  const runners = useQuery({ queryKey: ['cronhub', 'runners', scopeId], enabled: !!scopeId && (tab === 'runners' || tab === 'jobs'), queryFn: () => api.GET('/cronhub/runners', { query: { scope_id: scopeId } }) });
  const jobs = useQuery({ queryKey: ['cronhub', 'jobs', scopeId], enabled: !!scopeId && tab === 'jobs', queryFn: () => api.GET('/cronhub/jobs', { query: { scope_id: scopeId } }) });
  const revisions = useQuery({ queryKey: ['cronhub', 'revisions', scopeId, selectedJobId], enabled: !!scopeId && !!selectedJobId && tab === 'jobs', queryFn: () => api.GET('/cronhub/jobs/{id}/revisions', { path: { id: selectedJobId }, query: { scope_id: scopeId } }) });
  const runs = useQuery({ queryKey: ['cronhub', 'runs', scopeId], enabled: !!scopeId && tab === 'runs', queryFn: () => api.GET('/cronhub/runs', { query: { scope_id: scopeId } }) });
  const logs = useQuery({ queryKey: ['cronhub', 'logs', scopeId, selectedAttempt], enabled: !!scopeId && !!selectedAttempt && tab === 'runs', queryFn: () => api.GET('/cronhub/attempts/{id}/logs', { path: { id: selectedAttempt }, query: { scope_id: scopeId } }) });
  const settings = useQuery({ queryKey: ['cronhub', 'settings', scopeId], enabled: !!scopeId && tab === 'settings', queryFn: () => api.GET('/cronhub/settings', { query: { scope_id: scopeId } }) });
  const catalogData = useQuery({ queryKey: ['cronhub', 'catalog', scopeId], enabled: !!scopeId && (tab === 'settings' || tab === 'jobs'), queryFn: () => api.GET('/cronhub/catalog', { query: { scope_id: scopeId } }) });
  const runnerItems = runners.data?.items ?? [];
  const jobItems = jobs.data?.items ?? [];
  const catItems = catalogData.data?.items ?? [];
  const settingsChoices = useMemo(() => [...new Map(catItems.map(x => [`${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`, x])).values()], [catItems]);
  const currentChoice = settingsChoices.find(x => `${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}` === settingsChoice) ?? settingsChoices[0];
  const editingJob = jobItems.find(x => x.id === editingJobId);
  const selectedJob = jobItems.find(x => x.id === selectedJobId);
  const submitJob = () => {
    const body = { catalog_id: catalog, catalog_version: taskVersion, policy_id: policy, policy_version: policyVersion, mode, target_ids: targets.split(',').map(x => x.trim()).filter(Boolean), schedule: mode === 'central' ? schedule || undefined : undefined, timezone: mode === 'central' ? timezone : undefined, reason };
    if (editingJob) runAction('revise', { kind: 'reviseJob', id: editingJob.id, version: editingJob.version, body });
    else runAction('create', { kind: 'createJob', body: { ...body, slug, env } });
  };
  const editorEntry = settingsChoices.find(x => `${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}` === editorChoice);
  const mutate = useCronHubMutation<CronHubAction, { enrollment_token?: string } | null>({
    mutationFn: (api2, ctx, action) => performAction(api2, ctx, action) as Promise<{ enrollment_token?: string }>,
    onSuccess: (data) => { setToken(data?.enrollment_token ?? ''); setReason(''); setOutput(t('common.saved')); },
  });
  useEffect(() => { if (mutate.errorMessage) setOutput(mutate.errorMessage); }, [mutate.errorMessage]);
  const runAction = (_label: string, action: CronHubAction) => {
    if (!reason.trim()) { setOutput(t('common.reasonRequired')); return; }
    setOutput(''); setToken(''); mutate.mutate(action);
  };
  const activeQuery = tab === 'dashboard' ? dashboard : tab === 'runners' ? runners : tab === 'jobs' ? jobs : tab === 'runs' ? runs : settings;
  const jobAction = (row: Record<string, any>, act: string) => {
    if (act === 'history') { setSelectedJobId(row.id); setCompareRevisionId(''); return; }
    if (act === 'rollback') return selectedJob && runAction(act, { kind: 'rollbackRevision', id: selectedJob.id, version: selectedJob.version, revisionId: row.id, reason });
    if (act === 'revise') {
      setEditingJobId(row.id); setSlug(row.slug); setCatalog(row.catalog_id); setTaskVersion(row.catalog_version);
      setPolicy(row.policy_id); setPolicyVersion(row.policy_version); setEditorChoice(`${row.catalog_id}@${row.catalog_version}|${row.policy_id}@${row.policy_version}`);
      setMode(row.mode); setTargets((row.target_ids ?? []).join(',')); setSchedule(row.schedule ?? ''); setTimezone(row.timezone || defaultTimeZone());
      return;
    }
    if (act === 'approve' || act === 'publish') return runAction(act, { kind: act === 'approve' ? 'approveRevision' : 'publishRevision', id: row.id, version: row.version, revisionId: row.latest_revision_id, reason });
    if (act === 'run') return runAction(act, { kind: 'runJob', id: row.id, version: row.version, reason });
    return runAction(act, { kind: 'pauseJob', id: row.id, version: row.version, reason });
  };

  return <PageContainer className="space-y-5 px-6 py-6">
    <PageHeader title={t('page.title')} description={t('page.description')} />
    <div className="flex flex-wrap items-end gap-3">
      <label className="grid gap-1 text-sm font-medium">{t('common.scope')}<Select value={scopeId} onChange={e => setScope(e.target.value || null)}><option value="">{t('common.selectScope')}</option>{(groups.data?.items ?? []).map((g: { id: string; name: string }) => <option key={g.id} value={g.id}>{g.name}</option>)}</Select></label>
      <nav aria-label={t('common.navigation')} className="flex flex-wrap gap-1">{tabs.map(x => <Button key={x} variant={tab === x ? 'primary' : 'ghost'} onClick={() => { setTab(x); history.replaceState(null, '', x === 'dashboard' ? '/cronhub' : `/cronhub/${x}`); }}>{L.tab(x)}</Button>)}</nav>
    </div>
    {!scopeId ? <Card><CardContent className="py-8 text-sm text-[var(--wk-muted-fg)]">{t('common.selectScope')}</CardContent></Card> : <>
      <DataRegion isLoading={activeQuery.isLoading} error={activeQuery.error} isEmpty={false} onRetry={() => void activeQuery.refetch()}>
        {tab === 'dashboard' && dashboard.data && <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">{Object.entries(dashboard.data).map(([k,v]) => <Card key={k}><CardHeader><CardTitle>{L.dashboard(k)}</CardTitle></CardHeader><CardContent className="text-3xl font-semibold">{String(v ?? '—')}</CardContent></Card>)}</div>}
        {tab === 'runners' && <Card><CardHeader><CardTitle>{t('tabs.runners')}</CardTitle></CardHeader><CardContent className="space-y-4">{canManage && <><div className="grid gap-2 sm:grid-cols-4"><Input aria-label={t('runner.name')} placeholder={t('runner.name')} value={name} onChange={e=>setName(e.target.value)}/><Select aria-label={t('runner.serviceAccount')} value={sa} onChange={e=>setSa(e.target.value)}><option value="">{t('runner.serviceAccount')}</option>{(serviceAccounts.data?.items ?? []).map((item: {id:string;name:string})=><option key={item.id} value={item.id}>{item.name}</option>)}</Select><Select aria-label={t('columns.env')} value={env} onChange={e=>setEnv(e.target.value)}><option value="dev">{L.env('dev')}</option><option value="staging">{L.env('staging')}</option><option value="prod">{L.env('prod')}</option></Select><Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={reason} onChange={e=>setReason(e.target.value)}/></div><Button disabled={mutate.isPending || !name || !sa} onClick={()=>runAction('register',{ kind: 'registerRunner', body: {name,env,service_account_id:sa,reason} })}>{t('runner.register')}</Button></>}{token && <Card className="border-[var(--wk-warning)]"><CardContent className="space-y-2 py-4"><strong>{t('runner.oneTimeToken')}</strong><Input readOnly value={token}/><p className="text-sm">{t('runner.tokenWarning')}</p></CardContent></Card>}<Rows items={runnerItems} columns={['name','env','enabled','last_seen_at']} action={(row,act)=>runAction(act,{ kind: act === 'disable' ? 'disableRunner' : act === 'revoke' ? 'revokeRunner' : 'reenrollRunner', id: row.id, version: row.version, reason })} actions={canManage?['disable','revoke','reenroll']:[]} L={L}/></CardContent></Card>}
        {tab === 'jobs' && <Card>
          <CardHeader><CardTitle>{t('tabs.jobs')}</CardTitle></CardHeader>
          <CardContent className="space-y-4">
            {(canWrite || canPublish) && <>
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                {canWrite && <>
                  <Input aria-label={t('job.slug')} placeholder={t('job.slug')} value={slug} onChange={e => setSlug(e.target.value)} />
                  <Select aria-label={t('job.taskPolicy')} value={editorChoice} onChange={e => {
                    setEditorChoice(e.target.value);
                    const choice = settingsChoices.find(x => `${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}` === e.target.value);
                    if (choice) { setCatalog(choice.task_id); setTaskVersion(choice.task_version); setPolicy(choice.policy_id); setPolicyVersion(choice.policy_version); }
                  }}>
                    <option value="">{t('job.taskPolicy')}</option>
                    {settingsChoices.map(x => <option key={`${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`} value={`${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`}>{t('job.catalogOption', { task: x.task_id, taskVersion: x.task_version, policy: x.policy_id, policyVersion: x.policy_version })}</option>)}
                  </Select>
                  <Select aria-label={t('columns.mode')} value={mode} onChange={e => setMode(e.target.value)}><option value="manual">{L.mode('manual')}</option><option value="central">{L.mode('central')}</option></Select>
                  <Select aria-label={t('job.targets')} multiple size={Math.min(5, Math.max(2, runnerItems.length))} value={targets ? targets.split(',') : []} onChange={e => setTargets(Array.from(e.target.selectedOptions, option => option.value).join(','))}>
                    {runnerItems.filter(x => x.enabled && !x.revoked_at).map(x => <option key={x.id} value={x.id}>{t('job.runnerOption', { name: x.name, env: L.env(x.env) })}</option>)}
                  </Select>
                  <Input aria-label={t('job.schedule')} placeholder={t('job.schedule')} value={schedule} onChange={e => setSchedule(e.target.value)} />
                  {mode === 'central' && <Input aria-label={t('job.timezone')} placeholder={t('job.timezone')} value={timezone} onChange={e => setTimezone(e.target.value)} />}
                </>}
              </div>
              <Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={reason} onChange={e => setReason(e.target.value)} />
              {canWrite && <div className="flex gap-2"><Button disabled={mutate.isPending || (!editingJob && !slug) || !catalog || !policy || !targets || (mode === 'central' && (!schedule || !timezone))} onClick={submitJob}>{t(editingJob ? 'job.createRevision' : 'job.createDraft')}</Button>{editingJob && <Button variant="outline" onClick={() => setEditingJobId('')}>{t('common.cancelEdit')}</Button>}</div>}
            </>}
            <Rows items={jobItems} columns={['slug','env','latest_state','mode','schedule']} actions={row => [
              'history',
              ...(canWrite ? ['revise'] : []),
              ...(canApprove && row.latest_state === 'submitted' ? ['approve'] : []),
              ...(canPublish && row.latest_state === 'approved' ? ['publish'] : []),
              ...(canRun && row.latest_state === 'published' && row.mode === 'manual' ? ['run'] : []),
              ...(canManage && row.mode === 'central' ? ['pause'] : []),
            ]} action={jobAction} L={L} />
            {selectedJob && <Card><CardHeader><CardTitle>{t('job.revisionHistory', { slug: selectedJob.slug })}</CardTitle></CardHeader><CardContent className="space-y-3"><DataRegion isLoading={revisions.isLoading} error={revisions.error} isEmpty={!revisions.data?.items.length} onRetry={() => void revisions.refetch()} emptyTitle={t('job.noRevisions')}><Rows items={revisions.data?.items ?? []} columns={['revision_number','state','active','created_at']} actions={canPublish ? ['rollback'] : []} action={jobAction} L={L} />{revisions.data?.items.length ? <Select aria-label={t('job.compareRevision')} value={compareRevisionId} onChange={e => setCompareRevisionId(e.target.value)}><option value="">{t('job.compareRevision')}</option>{revisions.data.items.map(r => <option key={r.id} value={r.id}>{t('job.revisionOption', { number: r.revision_number, state: L.revisionState(r.state) })}</option>)}</Select> : null}{compareRevisionId && (() => { const left = revisions.data?.items.find(r => r.id === compareRevisionId); const right = revisions.data?.items.find(r => r.active); if (!left || !right) return null; const fields = ['catalog_id','catalog_version','policy_id','policy_version','mode','target_mode','target_ids','schedule','timezone'] as const; const changed = fields.filter(k => JSON.stringify(left[k]) !== JSON.stringify(right[k])); return <ul className="space-y-1 text-sm">{changed.length ? changed.map(k => <li key={k}>{t('job.diffChange', { field: L.jobField(k), from: String(left[k] ?? ''), to: String(right[k] ?? '') })}</li>) : <li>{t('job.noRevisionDiff')}</li>}</ul>; })()}</DataRegion></CardContent></Card>}
            <p className="text-sm text-[var(--wk-muted-fg)]">{t('job.approvalHint')}</p>
          </CardContent>
        </Card>}
        {tab === 'runs' && <Card><CardHeader><CardTitle>{t('tabs.runs')}</CardTitle></CardHeader><CardContent className="space-y-4"><Rows items={runs.data?.items ?? []} columns={['slug','runner_name','status','trigger_kind','created_at']} actions={row=>[...(canCancel && ['queued','running'].includes(row.status)?['cancel']:[]),...(canReadLogs?['logs']:[])]} action={(row,act)=>act==='logs'?setSelectedAttempt(row.attempt_id):runAction(act,{ kind: 'cancelAttempt', id: row.attempt_id, version: row.version, reason })} rowKeyField="attempt_id" L={L}/>{selectedAttempt && <Card><CardHeader><CardTitle>{t('run.logs')}</CardTitle></CardHeader><CardContent><DataRegion isLoading={logs.isLoading} error={logs.error} isEmpty={!logs.data?.output} onRetry={()=>void logs.refetch()} emptyTitle={t('run.logsEmpty')}>{logs.data?.output && <pre className="max-h-96 overflow-auto whitespace-pre-wrap rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-4 text-xs">{logs.data.output}</pre>}</DataRegion></CardContent></Card>}</CardContent></Card>}
        {tab === 'settings' && settings.data && <Card><CardHeader><CardTitle>{t('tabs.settings')}</CardTitle></CardHeader><CardContent className="space-y-3"><p>{t('settings.current')}: {settings.data.catalog_id ? t('settings.currentValue', { task: settings.data.catalog_id, taskVersion: settings.data.catalog_version, policy: settings.data.policy_id, policyVersion: settings.data.policy_version }) : t('common.notSet')}</p>{canManage && <><Select aria-label={t('settings.catalogChoice')} value={settingsChoice || (currentChoice ? `${currentChoice.task_id}@${currentChoice.task_version}|${currentChoice.policy_id}@${currentChoice.policy_version}` : '')} onChange={e=>setSettingsChoice(e.target.value)}><option value="">{t('settings.catalogChoice')}</option>{settingsChoices.map(c=><option key={`${c.task_id}@${c.task_version}|${c.policy_id}@${c.policy_version}`} value={`${c.task_id}@${c.task_version}|${c.policy_id}@${c.policy_version}`}>{t('job.catalogOption', { task: c.task_id, taskVersion: c.task_version, policy: c.policy_id, policyVersion: c.policy_version })}</option>)}</Select><Input aria-label={t('common.reason')} placeholder={t('common.reason')} value={reason} onChange={e=>setReason(e.target.value)}/><Button disabled={mutate.isPending || !currentChoice} onClick={()=>{const c=currentChoice; if(c && settings.data) runAction('settings',{ kind: 'updateSettings', version: settings.data.version, body: {catalog_id:c.task_id,catalog_version:c.task_version,policy_id:c.policy_id,policy_version:c.policy_version,reason} });}}>{t('settings.applyCatalog')}</Button></>}<p className="text-sm text-[var(--wk-muted-fg)]">{t('settings.catalogHint')}</p></CardContent></Card>}
      </DataRegion>
      {output && <p role="status" className="text-sm">{output}</p>}
    </>}
  </PageContainer>;
}

function cellText(c: string, v: unknown, row: Record<string, unknown>, L: ReturnType<typeof useCronHubLabels>): React.ReactNode {
  if (v === null || v === undefined || v === '') return '\u2014';
  if (typeof v === 'boolean') return <Badge variant={v ? 'success' : 'default'}>{L.yesNo(v)}</Badge>;
  if (c.endsWith('_at')) return L.dateTime(String(v));
  if (c === 'schedule') return `${String(v)}${row.timezone ? ` (${String(row.timezone)})` : ''}`;
  if (c === 'status') return L.status(String(v));
  if (c === 'latest_state' || c === 'state') return L.revisionState(String(v));
  if (c === 'mode') return L.mode(String(v));
  if (c === 'env') return L.env(String(v));
  if (c === 'trigger_kind') return L.trigger(String(v));
  return String(v);
}

function Rows({items,columns,actions=[],action,rowKeyField='id',L}: {items: Array<Record<string, any>>; columns:string[]; actions?:string[] | ((row:Record<string,any>)=>string[]); action?:(row:Record<string, any>,act:string)=>void; rowKeyField?:string; L: ReturnType<typeof useCronHubLabels>}) {
  const { t } = useTranslation('cronhub');
  if (!items.length) return <p className="py-6 text-sm text-[var(--wk-muted-fg)]">{t('common.empty')}</p>;
  const hasActions = items.some(row => (typeof actions === 'function' ? actions(row) : actions).length > 0);
  return <div className="overflow-x-auto"><table className="w-full text-left text-sm"><thead><tr className="border-b border-[var(--wk-border)]">{columns.map(c=><th className="p-2 font-medium" key={c}>{L.column(c)}</th>)}{hasActions&&<th className="p-2">{t('common.actions')}</th>}</tr></thead><tbody>{items.map(row=>{const rowActions=typeof actions==='function'?actions(row):actions;return <tr key={row[rowKeyField]} className="border-b border-[var(--wk-border)]">{columns.map(c=><td className="p-2" key={c}>{cellText(c,row[c],row,L)}</td>)}{hasActions&&<td className="flex gap-2 p-2">{rowActions.map(a=><Button key={a} size="sm" variant={a==='revoke'||a==='cancel'?'danger':'outline'} onClick={()=>action?.(row,a)}>{L.action(a)}</Button>)}</td>}</tr>})}</tbody></table></div>;
}
