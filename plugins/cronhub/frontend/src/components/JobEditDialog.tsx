import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  FormDialog, FormErrorSummary, FormField, Input, Select, applyProblemErrorsToForm, useConflict412, useToast, useWebkitForm, versionIfMatch,
} from '@hieunyit/webkit-ui';
import { isApiError, useAuth } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { taskPolicyKey, uniqueTaskPolicies } from '../lib/catalog';
import { describeCronHubError } from '../lib/errors';
import { defaultTimeZone } from '../lib/format';
import { useCronHubLabels } from '../lib/labels';
import { MAX_PAGE_SIZE, collectAll, findInPages } from '../lib/pages';
import { jobFormSchema, type JobFormValues } from '../lib/validation';
import { ChangePreview, type PreviewRow } from './ChangePreview';

const FIELDS = ['slug', 'env', 'task_policy', 'mode', 'target_ids', 'schedule', 'timezone', 'reason'];
const EMPTY: JobFormValues = { slug: '', env: 'dev', task_policy: '', mode: 'manual', target_ids: [], schedule: '', timezone: defaultTimeZone(), reason: '' };

const toValues = (job: Job): JobFormValues => ({
  slug: job.slug,
  env: job.env === 'staging' || job.env === 'prod' ? job.env : 'dev',
  task_policy: taskPolicyKey({ task_id: job.catalog_id, task_version: job.catalog_version, policy_id: job.policy_id, policy_version: job.policy_version }),
  mode: job.mode === 'central' ? 'central' : 'manual',
  target_ids: job.target_ids,
  schedule: job.schedule ?? '',
  timezone: job.timezone || defaultTimeZone(),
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
  const { scope } = useAuth();
  const { toast } = useToast();
  const scopeId = scope ?? '';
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
  const choices = uniqueTaskPolicies(catalog.data ?? []);
  const targets = (runners.data ?? []).filter((r) => r.enabled && !r.revoked_at);

  const conflict = useConflict412<JobFormValues>({
    form,
    fieldLabels: { task_policy: t('job.taskPolicy'), mode: L.column('mode'), target_ids: t('job.targets'), schedule: t('job.schedule'), timezone: t('job.timezone') },
    loadLatest: async () => {
      const latest = await findInPages((page_token) => api.GET('/cronhub/jobs', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE, page_token } }), (j) => j.id === job?.id);
      if (!latest) throw new Error('job disappeared');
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
  const central = values.mode === 'central';
  const picked = choices.find((x) => taskPolicyKey(x) === values.task_policy);

  const onSubmit = form.handleSubmit(async (v) => {
    const chosen = choices.find((x) => taskPolicyKey(x) === v.task_policy);
    if (!chosen) return;
    setErrors([]);
    const isCentral = v.mode === 'central';
    const body = {
      catalog_id: chosen.task_id, catalog_version: chosen.task_version, policy_id: chosen.policy_id, policy_version: chosen.policy_version,
      mode: v.mode, target_ids: v.target_ids,
      // The time zone is only meaningful (and only sent) for central schedules.
      schedule: isCentral ? v.schedule : undefined,
      timezone: isCentral ? v.timezone : undefined,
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
      if (isApiError(err) && err.problem.errors?.length) setErrors(applyProblemErrorsToForm(err, form.setError, FIELDS));
      else setErrors([describeCronHubError(err, t)]);
    }
  });

  const preview: PreviewRow[] = [
    { label: t('job.taskPolicy'), before: job ? changed(toValues(job).task_policy, choices) : undefined, after: picked ? taskLabel(picked) : '' },
    { label: L.column('mode'), before: job ? L.mode(job.mode) : undefined, after: L.mode(values.mode) },
    { label: t('job.targets'), before: job ? String(job.target_ids.length) : undefined, after: String(values.target_ids.length) },
    ...(central ? [{ label: t('job.schedule'), before: job?.schedule ?? undefined, after: `${values.schedule} (${values.timezone})` }] : []),
  ];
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
        </Select>
      </FormField>
      <FormField label={t('job.targets')} description={t('job.targetsHint')} error={form.formState.errors.target_ids?.message as string | undefined} required>
        <Select multiple size={Math.min(6, Math.max(3, targets.length))} {...form.register('target_ids')}>
          {targets.map((x) => <option key={x.id} value={x.id}>{t('job.runnerOption', { name: x.name, env: L.env(x.env) })}</option>)}
        </Select>
      </FormField>
      {central && (
        <>
          <FormField label={t('job.schedule')} error={form.formState.errors.schedule?.message} required>
            <Input autoComplete="off" {...form.register('schedule')} />
          </FormField>
          <FormField label={t('job.timezone')} error={form.formState.errors.timezone?.message} required>
            <Input autoComplete="off" {...form.register('timezone')} />
          </FormField>
        </>
      )}
      <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
        <Input autoComplete="off" {...form.register('reason')} />
      </FormField>
      <ChangePreview title={t('job.preview')} note={job ? t('job.previewRevise') : t('job.previewCreate')} rows={preview} />
    </FormDialog>
  );
}
