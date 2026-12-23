import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { ConfirmDialog, FormDialog, FormErrorSummary, FormField, Input, useToast, useWebkitForm } from '@hieunyit/webkit-ui';
import { isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Mutation } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { reasonFormSchema, type ReasonValues } from '../lib/validation';
import { useCronHubLabels } from '../lib/labels';
import { useScopeId } from '../lib/scope';

/** What the user is about to do, spelled out so the dialog can name its exact target. */
export interface ActionSpec {
  /** Dialog title, e.g. "Publish revision 3". */
  title: string;
  /** Lines naming the target record(s): job, runner, revision, environment... */
  target: string[];
  /** Label of the final button. */
  confirmLabel: string;
  danger: boolean;
  /** Ask for a second confirmation after the reason (irreversible or state-changing actions). */
  confirm: boolean;
  /** Shown instead of the generic permission message when the server answers 403 (not for a missing step-up). */
  forbiddenMessage?: string;
  /** Revision shown in the dialog so approve/publish name the exact target revision. */
  revision?: { jobId: string; revisionId: string };
  build: (reason: string) => CronHubAction;
}

/**
 * Reason + confirmation flow for every state-changing action that is not a field form. The reason is a field of
 * this dialog (its own state, validated by zod), then ConfirmDialog asks for the final go-ahead.
 */
export function ActionDialog({ spec, onClose, onDone }: { spec: ActionSpec | null; onClose: () => void; onDone?: (result: Mutation | null | undefined, action: CronHubAction) => void }) {
  const { t } = useTranslation('cronhub');
  const { toast } = useToast();
  const [stage, setStage] = useState<'reason' | 'confirm'>('reason');
  const [reason, setReason] = useState('');
  const [errors, setErrors] = useState<string[]>([]);
  const schema = useMemo(() => reasonFormSchema((k) => t(k)), [t]);
  const form = useWebkitForm<ReasonValues>(schema, { defaultValues: { reason: '' } });
  const mutation = useCronHubMutation<CronHubAction, Mutation | null | undefined>({
    mutationFn: (api, ctx, action) => performAction(api, ctx, action),
  });
  const { reset: resetMutation } = mutation;

  useEffect(() => {
    if (!spec) return;
    setStage('reason');
    setReason('');
    setErrors([]);
    form.reset({ reason: '' });
    resetMutation();
  }, [spec, form, resetMutation]);

  const run = async (finalReason: string) => {
    if (!spec) return;
    setErrors([]);
    try {
      const action = spec.build(finalReason);
      const result = await mutation.mutateAsync(action);
      toast({ title: t('common.saved'), tone: 'success' });
      onDone?.(result, action);
      // Drop the response (it may carry a one-time token) from the mutation state right away.
      resetMutation();
      onClose();
    } catch {
      // The message comes from mutation.errorMessage (translated per status/code) and is shown below.
    }
  };
  const submitReason = form.handleSubmit(async (values) => {
    setReason(values.reason);
    if (spec?.confirm) setStage('confirm');
    else await run(values.reason);
  });

  const deniedByOwner = spec?.forbiddenMessage && isApiError(mutation.error) && mutation.error.status === 403 && mutation.error.code !== 'reauthentication_required';
  const failure = deniedByOwner ? (spec?.forbiddenMessage ?? null) : mutation.errorMessage;
  if (!spec) return null;
  return (
    <>
      <FormDialog
        open={stage === 'reason'}
        onClose={onClose}
        title={spec.title}
        isSubmitting={form.formState.isSubmitting || mutation.isPending}
        isDirty={form.formState.isDirty}
        submitLabel={spec.confirm ? t('common.continue') : spec.confirmLabel}
        onSubmit={submitReason}
      >
        <FormErrorSummary errors={[...errors, ...(failure && stage === 'reason' ? [failure] : [])]} />
        <TargetSummary lines={spec.target} revision={spec.revision} />
        <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
          <Input autoComplete="off" {...form.register('reason')} />
        </FormField>
      </FormDialog>
      <ConfirmDialog
        open={stage === 'confirm'}
        onClose={() => setStage('reason')}
        onConfirm={() => run(reason)}
        title={spec.title}
        description={[...spec.target, `${t('common.reason')}: ${reason}`].join('\n')}
        confirmLabel={spec.confirmLabel}
        danger={spec.danger}
        loading={mutation.isPending}
        error={failure}
      />
    </>
  );
}

function TargetSummary({ lines, revision }: { lines: string[]; revision?: { jobId: string; revisionId: string } }) {
  const { t } = useTranslation('cronhub');
  return (
    <section aria-label={t('common.target')} className="space-y-1 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3 text-sm">
      {lines.map((line) => <p key={line}>{line}</p>)}
      {revision && <RevisionSummary jobId={revision.jobId} revisionId={revision.revisionId} />}
    </section>
  );
}

/** Reads the exact revision an approve/publish will act on (it is immutable) and states what it contains. */
function RevisionSummary({ jobId, revisionId }: { jobId: string; revisionId: string }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'revision', scopeId, jobId, revisionId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs/{id}/revisions/{revision}', { path: { id: jobId, revision: revisionId }, query: { scope_id: scopeId } }),
  });
  if (q.isLoading) return <p>{t('common.loading')}</p>;
  if (q.error || !q.data) return <p role="alert">{t('errors.generic')}</p>;
  const r = q.data;
  return (
    <>
      <p className="font-medium">{t('job.revisionOption', { number: r.revision_number, state: L.revisionState(r.state) })}</p>
      <p>{t('job.catalogOption', { task: r.catalog_id, taskVersion: r.catalog_version, policy: r.policy_id, policyVersion: r.policy_version })}</p>
      <p>{L.mode(r.mode)}{r.schedule ? ` · ${r.schedule}${r.timezone ? ` (${r.timezone})` : ''}` : ''}</p>
      <p>{t('job.targetCount', { count: r.target_ids.length })}</p>
    </>
  );
}
