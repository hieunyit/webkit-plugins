import { useEffect, useMemo, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  ConfirmDialog, FormDialog, FormErrorSummary, FormField, Input, Select, applyProblemErrorsToForm, useConflict412, useToast, useWebkitForm, versionIfMatch,
} from '@hieunyit/webkit-ui';
import { isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { useCronHubLabels } from '../lib/labels';
import { RECONCILE_OUTCOMES, reconcileOutcomesFor, type ReconcileOutcome } from '../lib/rules';
import { reconcileFormSchema, type ReconcileFormValues } from '../lib/validation';
import { useScopeId } from '../lib/scope';

/** The attempt to reconcile, as read from GET /cronhub/executions/{id} or GET /cronhub/runs. */
export interface ReconcileTarget {
  executionId: string;
  attemptId: string;
  /** The attempt's own version: it is the If-Match of the reconcile. */
  version: number;
  slug: string;
  runnerName: string;
  /** Not part of the executions list rows; the detail page knows it. */
  attemptNo?: number;
  status: string;
  startedAt: string | null;
}

const FIELDS = ['outcome', 'reason'];

/**
 * Records the authorized decision for an attempt whose status is unknown (plan cronhub-acceptance.md:13: reconciliation
 * evidence and the decision of an authorized person before anything new may run). Step one is a FormDialog with the
 * outcome (only `cancelled` when the attempt never started) and the evidence as the reason; step two is a ConfirmDialog
 * that names the attempt and the outcome. 422 pointers land on the fields, 412 opens the standard comparison with the
 * latest attempt version, and 409 (attempt no longer unknown, or an outcome it cannot take) refreshes the page data.
 */
export function ReconcileDialog({ target, onClose }: { target: ReconcileTarget | null; onClose: () => void }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const qc = useQueryClient();
  const { toast } = useToast();
  const scopeId = useScopeId();
  const allowed = useMemo(() => (target ? reconcileOutcomesFor({ started_at: target.startedAt }) : RECONCILE_OUTCOMES), [target]);
  const [stage, setStage] = useState<'form' | 'confirm'>('form');
  const [values, setValues] = useState<ReconcileFormValues>({ outcome: '', reason: '' });
  const [errors, setErrors] = useState<string[]>([]);
  const schema = useMemo(() => reconcileFormSchema((k) => t(k), allowed), [t, allowed]);
  const form = useWebkitForm<ReconcileFormValues>(schema, { defaultValues: { outcome: '', reason: '' } });
  const mutation = useCronHubMutation<CronHubAction, unknown>({ mutationFn: (a, ctx, action) => performAction(a, ctx, action) });
  const { reset: resetMutation } = mutation;

  const conflict = useConflict412<ReconcileFormValues>({
    form,
    fieldLabels: { outcome: t('run.reconcile.outcome'), reason: t('common.reason') },
    loadLatest: async () => {
      if (!target) throw new Error('no attempt to reload');
      const latest = await api.GET('/cronhub/executions/{id}', { path: { id: target.executionId }, query: { scope_id: scopeId } });
      const attempt = latest.targets.flatMap((x) => x.attempts).find((a) => a.id === target.attemptId);
      // The attempt moved on (no longer unknown): nothing to compare, the generic stale message applies.
      if (!attempt || attempt.status !== 'unknown') throw new Error('attempt is no longer unknown');
      return { values: form.getValues(), etag: versionIfMatch(attempt.version) };
    },
  });
  const { begin } = conflict;
  useEffect(() => {
    if (!target) return;
    const only = reconcileOutcomesFor({ started_at: target.startedAt });
    form.reset({ outcome: only.length === 1 ? only[0]! : '', reason: '' });
    begin(versionIfMatch(target.version));
    setStage('form');
    setErrors([]);
    resetMutation();
  }, [target, form, begin, resetMutation]);

  const send = async (v: ReconcileFormValues) => {
    if (!target) return;
    setErrors([]);
    try {
      await mutation.mutateAsync({
        kind: 'reconcileAttempt', id: target.attemptId, version: target.version, ifMatch: conflict.ifMatch,
        outcome: v.outcome as ReconcileOutcome, reason: v.reason,
      });
      toast({ title: t('common.saved'), tone: 'success' });
      onClose();
    } catch (err) {
      if (await conflict.handle(err, v)) { setStage('form'); return; }
      if (isApiError(err) && err.status === 422 && err.problem.errors?.length) {
        setStage('form');
        setErrors(applyProblemErrorsToForm(err, form.setError, FIELDS));
        return;
      }
      // 409: the attempt changed (or cannot take the outcome); show the current state behind the dialog.
      if (isApiError(err) && err.status === 409) void qc.invalidateQueries({ queryKey: [CRONHUB_QUERY_ROOT] });
    }
  };
  const onSubmit = form.handleSubmit(async (v) => {
    setValues(v);
    setStage('confirm');
  });

  if (!target) return null;
  const failure = mutation.errorMessage;
  const name = target.slug;
  const targetLine = target.attemptNo
    ? t('run.reconcile.target', { name, runner: target.runnerName, number: target.attemptNo, status: L.status(target.status) })
    : t('run.reconcile.targetShort', { name, runner: target.runnerName, status: L.status(target.status) });
  return (
    <>
      <FormDialog
        open={stage === 'form'}
        onClose={onClose}
        title={t('run.reconcile.title', { name })}
        description={t('run.reconcile.hint')}
        isSubmitting={form.formState.isSubmitting || mutation.isPending}
        isDirty={form.formState.isDirty}
        submitLabel={t('common.continue')}
        onSubmit={onSubmit}
        conflict={conflict}
      >
        <FormErrorSummary errors={errors} />
        <section aria-label={t('common.target')} className="space-y-1 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3 text-sm">
          <p>{targetLine}</p>
          {allowed.length === 1 && <p>{t('run.reconcile.neverStarted')}</p>}
        </section>
        <FormField label={t('run.reconcile.outcome')} error={form.formState.errors.outcome?.message} required>
          <Select {...form.register('outcome')}>
            {allowed.length > 1 && <option value="">{t('run.reconcile.outcomeChoose')}</option>}
            {allowed.map((o) => <option key={o} value={o}>{L.status(o)}</option>)}
          </Select>
        </FormField>
        <FormField label={t('common.reason')} description={t('run.reconcile.reasonHint')} error={form.formState.errors.reason?.message} required>
          <Input autoComplete="off" {...form.register('reason')} />
        </FormField>
      </FormDialog>
      <ConfirmDialog
        open={stage === 'confirm'}
        onClose={() => setStage('form')}
        onConfirm={() => send(values)}
        title={t('run.reconcile.title', { name })}
        description={[targetLine, t('run.reconcile.outcomeLine', { outcome: L.status(values.outcome) }), `${t('common.reason')}: ${values.reason}`, t('run.reconcile.confirmWarning')].join('\n')}
        confirmLabel={t('run.reconcile.confirmLabel')}
        danger
        loading={mutation.isPending}
        error={failure}
      />
    </>
  );
}
