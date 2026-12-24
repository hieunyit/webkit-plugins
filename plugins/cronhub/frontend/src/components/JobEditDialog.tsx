import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  FormDialog, FormErrorSummary, FormField, Input, Select, applyProblemErrorsToForm, useConflict412, useToast, useWebkitForm, versionIfMatch,
} from '@hieunyit/webkit-ui';
import { isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { describeCronHubError } from '../lib/errors';
import { defaultTimeZone, formatDuration } from '../lib/format';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, collectAll } from '../lib/pages';
import { jobFormSchema, type JobFormValues } from '../lib/validation';
import { ChangePreview, type PreviewRow } from './ChangePreview';
import { useScopeId } from '../lib/scope';

const FIELDS = ['slug', 'env', 'task_policy', 'mode', 'target_ids', 'schedule', 'timezone', 'offline_minutes', 'max_run_minutes', 'concurrency_policy', 'max_parallel', 'reason'];
const EMPTY: JobFormValues = { slug: '', env: 'dev', task_policy: '', mode: 'manual', target_ids: [], schedule: '', timezone: defaultTimeZone(), offline_minutes: '60', max_run_minutes: '', concurrency_policy: 'skip', max_parallel: '2', reason: '' };

const toValues = (job: Job): JobFormValues => ({
  slug: job.slug,
  env: job.env === 'staging' || job.env === 'prod' ? job.env : 'dev',
  task_policy: taskPolicyKey({ task_id: job.catalog_id, task_version: job.catalog_version, policy_id: job.policy_id, policy_version: job.policy_version }),
  mode: job.mode === 'central' || job.mode === 'local' ? job.mode : 'manual',
  target_ids: job.target_ids,
  schedule: job.schedule ?? '',
  timezone: job.timezone || defaultTimeZone(),
  offline_minutes: job.offline_ttl_seconds ? String(Math.round(job.offline_ttl_seconds / 60)) : '60',
  max_run_minutes: String(Math.round(job.max_run_seconds / 60)),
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

  const conflict = useConflict412<JobFormValues>({
    form,
    fieldLabels: { task_policy: t('job.taskPolicy'), mode: L.column('mode'), target_ids: t('job.targets'), schedule: t('job.schedule'), timezone: t('job.timezone'), offline_minutes: t('job.offlineMinutes'), max_run_minutes: t('job.maxRunMinutes'), concurrency_policy: t('job.concurrencyPolicy'), max_parallel: t('job.maxParallel') },
    loadLatest: async () => {
      if (!job) throw new Error('no job to reload');
      const latest = await api.GET('/cronhub/jobs/{id}', { path: { id: job.id }, query: { scope_id: scopeId } });
      // Keep the user's reason; everything else comes from the latest server copy.
      return { values: { ...toValues(latest), reason: form.getValues('reason') }, etag: versionIfMatch(latest.version) };
    },
  });
  const { begin } = conflict;
  const { reset: resetMutation } = mutation;
  useEffect(() => {
    if (!open) return;
    form.reset(job ? toValues(job) : EMPTY);
    begin(versionIfMatch(job?.version));
    setErrors([]);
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

  const onSubmit = form.handleSubmit(async (v) => {
    const chosen = choices.find((x) => taskPolicyKey(x) === v.task_policy);
    if (!chosen) return;
    setErrors([]);
    const isScheduled = v.mode === 'central' || v.mode === 'local';
    const body = {
      catalog_id: chosen.task_id, catalog_version: chosen.task_version, policy_id: chosen.policy_id, policy_version: chosen.policy_version,
      mode: v.mode, target_ids: v.target_ids,
      // Schedule and time zone are only meaningful (and only sent) for scheduled modes.
      schedule: isScheduled ? v.schedule : undefined,
      timezone: isScheduled ? v.timezone : undefined,
      offline_ttl_seconds: v.mode === 'local' ? Number(v.offline_minutes) * 60 : undefined,
      // Revising: an empty or untouched field sends nothing, so the server keeps the latest value to the second (a
      // value that is not a whole number of minutes would otherwise be rounded here).
      max_run_seconds: v.max_run_minutes && !(job && v.max_run_minutes === toValues(job).max_run_minutes) ? Number(v.max_run_minutes) * 60 : undefined,
      // Local jobs are not subject to the overlap policy yet (PR R2): send skip, the neutral value.
      concurrency_policy: v.mode === 'local' ? 'skip' as const : v.concurrency_policy,
      max_parallel: v.mode !== 'local' && v.concurrency_policy === 'parallel' ? Number(v.max_parallel) : undefined,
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

  const preview: PreviewRow[] = [
    { label: t('job.taskPolicy'), before: job ? changed(toValues(job).task_policy, choices) : undefined, after: picked ? taskLabel(picked) : '' },
    { label: L.column('mode'), before: job ? L.mode(job.mode) : undefined, after: L.mode(values.mode) },
    { label: t('job.targets'), before: job ? String(job.target_ids.length) : undefined, after: String(values.target_ids.length) },
    ...(scheduled ? [{ label: t('job.schedule'), before: job?.schedule ?? undefined, after: `${values.schedule} (${values.timezone})` }] : []),
    { label: t('job.maxRunMinutes'), before: job ? formatDuration(job.max_run_seconds, t) : undefined, after: job && (!values.max_run_minutes || values.max_run_minutes === toValues(job).max_run_minutes) ? formatDuration(job.max_run_seconds, t) : values.max_run_minutes ? formatDuration(Number(values.max_run_minutes) * 60, t) : t('job.maxRunDefault') },
    ...(!local ? [{ label: t('job.concurrencyPolicy'), before: job ? policyLabel(job.concurrency_policy, job.max_parallel) : undefined, after: policyLabel(values.concurrency_policy, Number(values.max_parallel)) }] : []),
    ...(local ? [{ label: t('job.offlineMinutes'), before: job?.offline_ttl_seconds ? String(Math.round(job.offline_ttl_seconds / 60)) : undefined, after: values.offline_minutes }] : []),
  ];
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
      submitDisabled={!catalog.data}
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
      <FormField label={t('job.taskPolicy')} error={form.formState.errors.task_policy?.message} required>
        <Select {...form.register('task_policy')}>
          <option value="">{t('job.taskPolicy')}</option>
          {choices.map((x) => <option key={taskPolicyKey(x)} value={taskPolicyKey(x)}>{taskLabel(x)}</option>)}
        </Select>
      </FormField>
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
          {targets.map((x) => <option key={x.id} value={x.id}>{t('job.runnerOption', { name: x.name, env: L.env(x.env) })}</option>)}
        </Select>
      </FormField>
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
      {!local && (
        <>
          <FormField label={t('job.concurrencyPolicy')} description={t('job.concurrencyPolicyHint')} error={form.formState.errors.concurrency_policy?.message}>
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
        </>
      )}
      {local && <p role="note" className="text-sm text-[var(--wk-muted-fg)]">{t('job.maxRunHandover')}</p>}
      <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
        <Input autoComplete="off" {...form.register('reason')} />
      </FormField>
      <ChangePreview title={t('job.preview')} note={job ? t('job.previewRevise') : t('job.previewCreate')} rows={preview} />
    </FormDialog>
  );
}
