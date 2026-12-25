import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  FormDialog, FormErrorSummary, FormField, Input, Select, applyProblemErrorsToForm, useConflict412, useToast, useWebkitForm, versionIfMatch,
} from '@hieunyit/webkit-ui';
import { describeFieldError, isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job, type ScriptParameter } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { describeCronHubError } from '../lib/errors';
import { defaultTimeZone, formatDuration } from '../lib/format';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { argumentIssues, draftFromArguments, isRoot, offeredAccounts, scriptWriteProblems, summarizeArguments, takesScripts, toArguments, type ArgumentDraft } from '../lib/scriptJobs';
import { jobFormSchema, type JobFormValues } from '../lib/validation';
import { ChangePreview, type PreviewRow } from './ChangePreview';
import { ScriptTaskFields } from './ScriptTaskFields';
import { useScopeId } from '../lib/scope';
import { formatMemory, memoryInputText, parseMemorySize } from '../lib/memory';

const FIELDS = ['slug', 'env', 'task_policy', 'mode', 'target_ids', 'schedule', 'timezone', 'offline_minutes', 'max_run_minutes', 'memory_max', 'concurrency_policy', 'max_parallel', 'reason'];
const EMPTY: JobFormValues = { slug: '', env: 'dev', task_kind: 'catalog', task_policy: '', script_id: '', script_version_id: '', run_as: '', arguments: {}, mode: 'manual', target_ids: [], schedule: '', timezone: defaultTimeZone(), offline_minutes: '60', max_run_minutes: '', memory_max: '', concurrency_policy: 'skip', max_parallel: '2', reason: '' };
const NO_PARAMETERS: ScriptParameter[] = [];

/**
 * The memory_max of the request: undefined leaves it to the server (nothing typed on a new job, or a revision whose field
 * was not touched), null clears the limit, a number sets it. The server keeps the latest revision's value when it is absent.
 */
function memoryPatch(typed: string, current: string | null): number | null | undefined {
  const text = typed.trim();
  if (current !== null && text === current) return undefined;
  if (text === '') return current !== null && current !== '' ? null : undefined;
  return parseMemorySize(text) ?? undefined;
}

const toValues = (job: Job): JobFormValues => ({
  slug: job.slug,
  env: job.env === 'staging' || job.env === 'prod' ? job.env : 'dev',
  task_kind: job.task_kind === 'script' ? 'script' : 'catalog',
  task_policy: job.catalog_id && job.catalog_version ? taskPolicyKey({ task_id: job.catalog_id, task_version: job.catalog_version, policy_id: job.policy_id, policy_version: job.policy_version }) : '',
  // The script itself comes from the revision (the job only carries the pinned version).
  script_id: '',
  script_version_id: job.script_version_id ?? '',
  run_as: job.task_kind === 'script' ? job.run_as : '',
  arguments: draftFromArguments(job.arguments),
  mode: job.mode === 'central' || job.mode === 'local' ? job.mode : 'manual',
  target_ids: job.target_ids,
  schedule: job.schedule ?? '',
  timezone: job.timezone || defaultTimeZone(),
  offline_minutes: job.offline_ttl_seconds ? String(Math.round(job.offline_ttl_seconds / 60)) : '60',
  max_run_minutes: String(Math.round(job.max_run_seconds / 60)),
  memory_max: memoryInputText(job.memory_max),
  concurrency_policy: job.concurrency_policy,
  max_parallel: job.max_parallel >= 2 ? String(job.max_parallel) : '2',
  reason: '',
});

/**
 * Create a draft job (job === null, open) or submit a new revision of `job`. Revisions are immutable, so "edit"
 * always means "propose a new revision"; the preview states that and lists what changes.
 * A 412 keeps the user's edits and opens the standard comparison against the latest server copy.
 */
export function JobEditDialog({ open, job, onClose }: { open: boolean; job: Job | null; onClose: () => void }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const { toast } = useToast();
  const scopeId = useScopeId();
  const mode = job ? 'revise' : 'create';
  const [errors, setErrors] = useState<string[]>([]);
  const [showArgumentIssues, setShowArgumentIssues] = useState(false);
  const [serverProblems, setServerProblems] = useState<ReturnType<typeof scriptWriteProblems> | null>(null);
  const schema = useMemo(() => jobFormSchema((k) => t(k), mode), [t, mode]);
  const form = useWebkitForm<JobFormValues>(schema, { defaultValues: EMPTY });
  const mutation = useCronHubMutation<CronHubAction, unknown>({ mutationFn: (a, ctx, action) => performAction(a, ctx, action) });

  const catalog = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'catalog', scopeId],
    enabled: !!scopeId && open,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/catalog', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const runners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'runners', 'all', scopeId],
    enabled: !!scopeId && open,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/runners', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const settings = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'settings', scopeId],
    enabled: !!scopeId && open,
    queryFn: () => api.GET('/cronhub/settings', { query: { scope_id: scopeId } }),
  });
  const choices = uniqueTaskPolicies(catalog.data ?? []);
  const targets = (runners.data ?? []).filter((r) => r.enabled && !r.revoked_at);
  // The script the job being revised pins (the job row only carries the version id).
  const pinned = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, job?.id ?? '', job?.latest_revision_id ?? ''],
    enabled: !!scopeId && open && job?.task_kind === 'script',
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: job?.id ?? '', revision: job?.latest_revision_id ?? '' }, query: { scope_id: scopeId } }),
  });

  const conflict = useConflict412<JobFormValues>({
    form,
    fieldLabels: { task_kind: t('job.taskKind'), script_version_id: t('job.script.version'), run_as: t('job.script.runAs'), task_policy: t('job.taskPolicy'), mode: L.column('mode'), target_ids: t('job.targets'), schedule: t('job.schedule'), timezone: t('job.timezone'), offline_minutes: t('job.offlineMinutes'), max_run_minutes: t('job.maxRunMinutes'), memory_max: t('job.memoryMax'), concurrency_policy: t('job.concurrencyPolicy'), max_parallel: t('job.maxParallel') },
    loadLatest: async () => {
      if (!job) throw new Error('no job to reload');
      const latest = await api.GET('/cronhub/jobs/{id}', { path: { id: job.id }, query: { scope_id: scopeId } });
      // Keep the user's reason; everything else comes from the latest server copy.
      const script_id = latest.task_kind === 'script'
        ? (await api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: job.id, revision: latest.latest_revision_id }, query: { scope_id: scopeId } })).script?.script_id ?? ''
        : '';
      return { values: { ...toValues(latest), script_id, reason: form.getValues('reason') }, etag: versionIfMatch(latest.version) };
    },
  });
  const { begin } = conflict;
  const { reset: resetMutation } = mutation;
  useEffect(() => {
    if (!open) return;
    form.reset(job ? toValues(job) : EMPTY);
    begin(versionIfMatch(job?.version));
    setErrors([]);
    setShowArgumentIssues(false);
    setServerProblems(null);
    resetMutation();
  }, [open, job, form, begin, resetMutation]);

  // <option>s arrive after the form was filled; re-apply the stored values so the selects show them.
  const catalogLoaded = Boolean(catalog.data);
  const runnersLoaded = Boolean(runners.data);
  useEffect(() => {
    if (open && catalogLoaded) form.setValue('task_policy', form.getValues('task_policy'));
  }, [open, catalogLoaded, form]);
  useEffect(() => {
    if (open && runnersLoaded) form.setValue('target_ids', form.getValues('target_ids'));
  }, [open, runnersLoaded, form]);

  const values = form.watch();
  const scheduled = values.mode === 'central' || values.mode === 'local';
  const local = values.mode === 'local';
  const picked = choices.find((x) => taskPolicyKey(x) === values.task_policy);
  const isScript = values.task_kind === 'script';

  // Script revisions: the scripts to pick from, the versions of the picked one and its parameters contract.
  const scripts = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'scripts', 'pick', scopeId],
    enabled: !!scopeId && open && isScript,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/scripts', { query: { scope_id: scopeId, archived: false, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const versions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-versions', 'pick', scopeId, values.script_id],
    enabled: !!scopeId && open && isScript && !!values.script_id,
    queryFn: () => collectAll((page_token) => api.GET('/cronhub/scripts/{id}/versions', { path: { id: values.script_id }, query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } })),
  });
  const versionList = versions.data ?? [];
  const version = versionList.find((x) => x.id === values.script_version_id);
  const parameters = version?.parameters ?? NO_PARAMETERS;
  const selectedTargets = targets.filter((r) => values.target_ids.includes(r.id));
  const accounts = offeredAccounts(selectedTargets);
  const root = isRoot(values.run_as);
  const issues = argumentIssues(parameters, values.arguments as ArgumentDraft, { root, optional: (p) => values.mode === 'manual' && p.manual === true });

  // Prefill the script of the revised job once its revision is read, and default to the newest version that can still be pinned.
  const pinnedScript = pinned.data?.script;
  useEffect(() => {
    if (open && job?.task_kind === 'script' && pinnedScript && !form.getValues('script_id')) form.setValue('script_id', pinnedScript.script_id);
  }, [open, job, pinnedScript, form]);
  const scriptsLoaded = Boolean(scripts.data);
  useEffect(() => {
    if (open && scriptsLoaded) form.setValue('script_id', form.getValues('script_id'));
  }, [open, scriptsLoaded, pinnedScript, form]);
  const versionsData = versions.data;
  useEffect(() => {
    if (!open || !versionsData || form.getValues('task_kind') !== 'script') return;
    // The <option>s arrive after the value was filled: re-apply it so the select shows it.
    if (versionsData.some((x) => x.id === form.getValues('script_version_id') && !x.revoked)) { form.setValue('script_version_id', form.getValues('script_version_id')); return; }
    form.setValue('script_version_id', versionsData.find((x) => !x.revoked)?.id ?? '');
  }, [open, versionsData, form]);
  // Values of parameters the new version no longer has are dropped.
  useEffect(() => {
    if (!versionsData || !version) return;
    const current = form.getValues('arguments');
    const names = new Set(version.parameters.map((p) => p.name));
    if (Object.keys(current).some((k) => !names.has(k))) form.setValue('arguments', Object.fromEntries(Object.entries(current).filter(([k]) => names.has(k))));
  }, [versionsData, version, form]);
  // Targets that cannot take the script (no managed_script/1, or not the interpreter) and accounts that the targets
  // do not all offer are dropped, so a switch of kind or version never submits a stale choice.
  const interpreter = version?.interpreter;
  useEffect(() => {
    if (!open || !runnersLoaded || form.getValues('task_kind') !== 'script') return;
    const ids = form.getValues('target_ids');
    const ok = ids.filter((id) => { const r = targets.find((x) => x.id === id); return r ? takesScripts(r, interpreter) : false; });
    if (ok.length !== ids.length) form.setValue('target_ids', ok);
  }, [open, runnersLoaded, isScript, interpreter, runners.data, form]);
  const accountKey = accounts.join('|');
  useEffect(() => {
    if (!open || !runnersLoaded || !isScript) return;
    const current = form.getValues('run_as');
    if (current && !accountKey.split('|').includes(current)) form.setValue('run_as', '');
    else form.setValue('run_as', current);
  }, [open, runnersLoaded, isScript, accountKey, form]);

  const onSubmit = form.handleSubmit(async (v) => {
    const chosen = choices.find((x) => taskPolicyKey(x) === v.task_policy);
    setErrors([]);
    setServerProblems(null);
    const scriptJob = v.task_kind === 'script';
    // A script revision names no catalog entry; its policy is the workspace's (settings), or the job's own when revising.
    const policy = scriptJob ? (job ?? settings.data) : chosen;
    const policyId = scriptJob ? (job ?? settings.data)?.policy_id : chosen?.policy_id;
    const policyVersion = scriptJob ? (job ?? settings.data)?.policy_version : chosen?.policy_version;
    if (!policy || !policyId || !policyVersion) {
      if (scriptJob) setErrors([t('job.script.noPolicy')]);
      return;
    }
    if (scriptJob) {
      setShowArgumentIssues(true);
      if (!version || version.revoked) { form.setError('script_version_id', { message: t('job.script.versionRevokedError') }); return; }
      if (argumentIssues(version.parameters, v.arguments as ArgumentDraft, { root: isRoot(v.run_as), optional: (p) => v.mode === 'manual' && p.manual === true }).size > 0) return;
    }
    const isScheduled = v.mode === 'central' || v.mode === 'local';
    const body = {
      task_kind: v.task_kind,
      ...(scriptJob
        ? { script_version_id: v.script_version_id, run_as: v.run_as, arguments: toArguments(version?.parameters ?? [], v.arguments as ArgumentDraft) }
        : { catalog_id: chosen?.task_id, catalog_version: chosen?.task_version }),
      policy_id: policyId, policy_version: policyVersion,
      mode: v.mode, target_ids: v.target_ids,
      // Schedule and time zone are only meaningful (and only sent) for scheduled modes.
      schedule: isScheduled ? v.schedule : undefined,
      timezone: isScheduled ? v.timezone : undefined,
      offline_ttl_seconds: v.mode === 'local' ? Number(v.offline_minutes) * 60 : undefined,
      // Revising: an empty or untouched field sends nothing, so the server keeps the latest value to the second (a
      // value that is not a whole number of minutes would otherwise be rounded here).
      max_run_seconds: v.max_run_minutes && !(job && v.max_run_minutes === toValues(job).max_run_minutes) ? Number(v.max_run_minutes) * 60 : undefined,
      // The memory limit of a script job. A new job sends it only when typed. A revision shows the current value in the
      // field: untouched sends nothing (the server keeps it), emptied sends null (back to the machine default).
      memory_max: scriptJob ? memoryPatch(v.memory_max, job ? toValues(job).memory_max : null) : undefined,
      // The overlap policy applies to every mode; a Local job runs it on the machine (PR R2).
      concurrency_policy: v.concurrency_policy,
      max_parallel: v.concurrency_policy === 'parallel' ? Number(v.max_parallel) : undefined,
      reason: v.reason,
    };
    try {
      await mutation.mutateAsync(job
        ? { kind: 'reviseJob', id: job.id, version: job.version, ifMatch: conflict.ifMatch, body }
        : { kind: 'createJob', body: { ...body, slug: v.slug, env: v.env } });
      toast({ title: t('common.saved'), tone: 'success' });
      onClose();
    } catch (err) {
      if (await conflict.handle(err, v)) return;
      const sp = scriptWriteProblems(err);
      const scripty = sp.arguments.size > 0 || sp.parameters.length > 0 || sp.targets.length > 0 || sp.scriptVersion || sp.runAs !== null;
      if (scripty && isApiError(err)) {
        // Pointers of the managed-scripts API: a typed argument, a parameters entry, a target, the version, the account.
        setServerProblems(sp);
        setShowArgumentIssues(true);
        const summary: string[] = [];
        for (const i of sp.parameters) summary.push(t('job.script.parameterRefused', { name: version?.parameters[i]?.name ?? String(i + 1) }));
        if (sp.targets.length) {
          form.setError('target_ids', { message: t('job.script.targetRefused') });
          summary.push(t('job.script.targetRefused'));
        }
        if (sp.arguments.size) summary.push(t('job.script.argumentsRefused', { names: [...sp.arguments.keys()].join(', ') }));
        for (const e of err.problem.errors ?? []) {
          const pointer = typeof e.pointer === 'string' ? e.pointer : '';
          if (/^\/(arguments|parameters|target_ids)\//.test(pointer) || pointer === '/script_version_id' || pointer === '/run_as') continue;
          const field = /^\/(\w+)$/.exec(pointer)?.[1];
          if (field && FIELDS.includes(field)) form.setError(field as keyof JobFormValues, { message: describeFieldError(e) });
          else summary.push(describeFieldError(e));
        }
        setErrors(summary);
        return;
      }
      if (isApiError(err) && err.problem.errors?.some((e) => e.pointer === '/offline_ttl_seconds')) {
        // The server names the API field (seconds); the form edits minutes, and the usual cause is the workspace limit.
        form.setError('offline_minutes', { message: t('job.offlineRefused') });
        setErrors([t('job.offlineRefused')]);
      } else if (isApiError(err) && err.problem.errors?.some((e) => e.pointer === '/max_run_seconds')) {
        // The form edits minutes; the server's reason is the workspace cap or a target runner's machine cap.
        form.setError('max_run_minutes', { message: t('job.maxRunRefused') });
        setErrors([t('job.maxRunRefused')]);
      } else if (isApiError(err) && err.problem.errors?.length) setErrors(applyProblemErrorsToForm(err, form.setError, FIELDS));
      else setErrors([describeCronHubError(err, t)]);
    }
  });

  const wasScript = job?.task_kind === 'script';
  const pinnedLabel = pinned.data?.script ? t('job.script.versionLine', { slug: pinned.data.script.slug, number: pinned.data.script.version_number }) : undefined;
  const pickedScript = scripts.data?.find((x) => x.id === values.script_id);
  const scriptLabel = version ? t('job.script.versionLine', { slug: pickedScript?.slug ?? pinnedScript?.slug ?? '', number: version.version_number }) : '';
  const preview: PreviewRow[] = [
    { label: t('job.taskKind'), before: job ? L.taskKind(wasScript ? 'script' : 'catalog') : undefined, after: L.taskKind(values.task_kind) },
    ...(isScript ? [
      { label: t('job.script.script'), before: wasScript ? pinnedLabel : undefined, after: scriptLabel },
      { label: t('job.script.digest'), before: wasScript ? (job?.script_digest ?? undefined)?.slice(0, 12) : undefined, after: version?.sha256.slice(0, 12) ?? '' },
      { label: t('job.script.runAs'), before: wasScript ? job?.run_as : undefined, after: values.run_as },
      { label: t('job.script.arguments'), before: wasScript ? summarizeArguments(job?.arguments) : undefined, after: summarizeArguments(toArguments(parameters, values.arguments as ArgumentDraft)) },
    ] : [
      { label: t('job.taskPolicy'), before: job ? changed(toValues(job).task_policy, choices) : undefined, after: picked ? taskLabel(picked) : '' },
    ]),
    { label: L.column('mode'), before: job ? L.mode(job.mode) : undefined, after: L.mode(values.mode) },
    { label: t('job.targets'), before: job ? String(job.target_ids.length) : undefined, after: String(values.target_ids.length) },
    ...(scheduled ? [{ label: t('job.schedule'), before: job?.schedule ?? undefined, after: `${values.schedule} (${values.timezone})` }] : []),
    { label: t('job.maxRunMinutes'), before: job ? formatDuration(job.max_run_seconds, t) : undefined, after: job && (!values.max_run_minutes || values.max_run_minutes === toValues(job).max_run_minutes) ? formatDuration(job.max_run_seconds, t) : values.max_run_minutes ? formatDuration(Number(values.max_run_minutes) * 60, t) : t('job.maxRunDefault') },
    ...(isScript ? [{ label: t('job.memoryMax'), before: job && wasScript ? memoryDisplay(job.memory_max) : undefined, after: memoryDisplay(parseMemorySize(values.memory_max)) }] : []),
    { label: t('job.concurrencyPolicy'), before: job ? policyLabel(job.concurrency_policy, job.max_parallel) : undefined, after: policyLabel(values.concurrency_policy, Number(values.max_parallel)) },
    ...(local ? [{ label: t('job.offlineMinutes'), before: job?.offline_ttl_seconds ? String(Math.round(job.offline_ttl_seconds / 60)) : undefined, after: values.offline_minutes }] : []),
  ];
  function memoryDisplay(bytes: number | null | undefined) {
    return typeof bytes === 'number' ? formatMemory(bytes) : t('job.memoryDefault');
  }
  function policyLabel(policy: string, n: number) {
    return policy === 'parallel' ? t('job.policyParallelCount', { count: n }) : t(`job.policyName.${policy}`);
  }
  function taskLabel(x: { task_id: string; task_version: string; policy_id: string; policy_version: string }) {
    return t('job.catalogOption', { task: x.task_id, taskVersion: x.task_version, policy: x.policy_id, policyVersion: x.policy_version });
  }
  function changed(key: string, list: ReturnType<typeof uniqueTaskPolicies>) {
    const x = list.find((c) => taskPolicyKey(c) === key);
    return x ? taskLabel(x) : key;
  }

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={job ? t('job.reviseTitle', { slug: job.slug }) : t('job.createTitle')}
      description={t('job.approvalHint')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
      submitLabel={job ? t('job.createRevision') : t('job.createDraft')}
      submitDisabled={isScript ? !settings.data : !catalog.data}
      onSubmit={onSubmit}
      conflict={conflict}
      size="lg"
    >
      <FormErrorSummary errors={errors} />
      {!job && (
        <>
          <FormField label={t('job.slug')} error={form.formState.errors.slug?.message} required>
            <Input autoComplete="off" {...form.register('slug')} />
          </FormField>
          <FormField label={L.column('env')} error={form.formState.errors.env?.message}>
            <Select {...form.register('env')}>
              <option value="dev">{L.env('dev')}</option>
              <option value="staging">{L.env('staging')}</option>
              <option value="prod">{L.env('prod')}</option>
            </Select>
          </FormField>
        </>
      )}
      <FormField label={t('job.taskKind')} description={t('job.taskKindHint')}>
        <Select {...form.register('task_kind')}>
          <option value="catalog">{L.taskKind('catalog')}</option>
          <option value="script">{L.taskKind('script')}</option>
        </Select>
      </FormField>
      {isScript ? (
        <ScriptTaskFields
          form={form}
          scripts={scripts.data ?? []}
          scriptsLoading={scripts.isLoading}
          orphan={pinnedScript ? { id: pinnedScript.script_id, label: pinnedScript.name } : null}
          versions={versionList}
          versionsLoading={versions.isLoading}
          accounts={accounts}
          hasTargets={selectedTargets.length > 0}
          parameters={parameters}
          argumentIssues={showArgumentIssues ? issues : new Map()}
          serverArgumentIssues={new Map([...(serverProblems?.arguments.keys() ?? [])].map((k) => [k, t('job.script.issue.server')]))}
          serverRunAs={serverProblems?.runAs ? (serverProblems.runAs.code === 'run_as_not_offered' ? t('job.script.runAsNotOffered') : t('job.script.runAsRefused')) : undefined}
          serverVersion={serverProblems?.scriptVersion ? t('job.script.versionRefused') : undefined}
          mode={values.mode}
        />
      ) : (
        <FormField label={t('job.taskPolicy')} error={form.formState.errors.task_policy?.message} required>
          <Select {...form.register('task_policy')}>
            <option value="">{t('job.taskPolicy')}</option>
            {choices.map((x) => <option key={taskPolicyKey(x)} value={taskPolicyKey(x)}>{taskLabel(x)}{x.drift ? ` · ${t('catalog.drift')}` : ''}</option>)}
          </Select>
        </FormField>
      )}
      <FormField label={L.column('mode')} error={form.formState.errors.mode?.message}>
        <Select {...form.register('mode')}>
          <option value="manual">{L.mode('manual')}</option>
          <option value="central">{L.mode('central')}</option>
          <option value="local">{L.mode('local')}</option>
        </Select>
      </FormField>
      {local && <p role="note" className="text-sm text-[var(--wk-muted-fg)]">{t('job.localExplanation')}</p>}
      <FormField label={t('job.targets')} description={t('job.targetsHint')} error={form.formState.errors.target_ids?.message as string | undefined} required>
        <Select multiple size={Math.min(6, Math.max(3, targets.length))} {...form.register('target_ids')}>
          {targets.map((x) => {
            const unsupported = isScript && !takesScripts(x, interpreter);
            return <option key={x.id} value={x.id} disabled={unsupported}>{unsupported ? t('job.script.targetUnsupported', { name: x.name, env: L.env(x.env) }) : t('job.runnerOption', { name: x.name, env: L.env(x.env) })}</option>;
          })}
        </Select>
      </FormField>
      {isScript && targets.some((x) => !takesScripts(x, interpreter)) && <p role="note" className="text-sm text-[var(--wk-muted-fg)]">{t('job.script.targetsHint')}</p>}
      {scheduled && (
        <>
          <FormField label={t('job.schedule')} error={form.formState.errors.schedule?.message} required>
            <Input autoComplete="off" {...form.register('schedule')} />
          </FormField>
          <FormField label={t('job.timezone')} error={form.formState.errors.timezone?.message} required>
            <Input autoComplete="off" {...form.register('timezone')} />
          </FormField>
          {local && (
            <FormField label={t('job.offlineMinutes')} description={t('job.offlineHint')} error={form.formState.errors.offline_minutes?.message} required>
              <Input inputMode="numeric" autoComplete="off" {...form.register('offline_minutes')} />
            </FormField>
          )}
        </>
      )}
      <FormField
        label={t('job.maxRunMinutes')}
        description={t(job ? 'job.maxRunHintRevise' : 'job.maxRunHint', { cap: formatDuration(settings.data?.max_run_cap_seconds ?? 21600, t) })}
        error={form.formState.errors.max_run_minutes?.message}
      >
        <Input inputMode="numeric" autoComplete="off" placeholder={job ? t('job.maxRunKeep') : t('job.maxRunDefault')} {...form.register('max_run_minutes')} />
      </FormField>
      <p role="note" className="text-sm text-[var(--wk-muted-fg)]">{t('job.maxRunHung')}</p>
      {isScript && (
        <FormField label={t('job.memoryMax')} description={t('job.memoryMaxHint')} error={form.formState.errors.memory_max?.message}>
          <Input autoComplete="off" placeholder={t('job.memoryDefault')} {...form.register('memory_max')} />
        </FormField>
      )}
      <FormField label={t('job.concurrencyPolicy')} description={t(local ? 'job.concurrencyPolicyHintLocal' : 'job.concurrencyPolicyHint')} error={form.formState.errors.concurrency_policy?.message}>
        <Select {...form.register('concurrency_policy')}>
          <option value="skip">{t('job.policyName.skip')}</option>
          <option value="queue">{t('job.policyName.queue')}</option>
          <option value="parallel">{t('job.policyName.parallel')}</option>
        </Select>
      </FormField>
      {values.concurrency_policy === 'parallel' && (
        <FormField label={t('job.maxParallel')} description={t('job.maxParallelHint')} error={form.formState.errors.max_parallel?.message} required>
          <Input inputMode="numeric" autoComplete="off" {...form.register('max_parallel')} />
        </FormField>
      )}
      {local && <p role="note" className="text-sm text-[var(--wk-muted-fg)]">{t('job.maxRunHandover')}</p>}
      <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
        <Input autoComplete="off" {...form.register('reason')} />
      </FormField>
      <ChangePreview title={t('job.preview')} note={job ? t('job.previewRevise') : t('job.previewCreate')} rows={preview} />
    </FormDialog>
  );
}
