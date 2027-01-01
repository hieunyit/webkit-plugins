import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FormDialog, FormErrorSummary, FormField, Input, Select, applyProblemErrorsToForm, useToast, useWebkitForm } from '@hieunyit/webkit-ui';
import { isApiError } from '@hieunyit/webkit-core';
import { performAction, type CronHubAction } from '../api/actions';
import { type Mutation } from '../api/client';
import { useCronHubMutation } from '../api/useCronHubMutation';
import { describeCronHubError } from '../lib/errors';
import { useScopeId } from '../lib/scope';
import { useCronHubLabels } from '../lib/labels';
import type { EnrollmentContext } from '../hooks/useEnrollmentToken';
import { runnerFormSchema, type RunnerFormValues } from '../lib/validation';

const FIELDS = ['name', 'env', 'reason'];

export function RunnerRegisterDialog({ open, onClose, onRegistered }: { open: boolean; onClose: () => void; onRegistered: (token: string, context?: EnrollmentContext) => void }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const scopeId = useScopeId();
  const { toast } = useToast();
  const [errors, setErrors] = useState<string[]>([]);
  const schema = useMemo(() => runnerFormSchema((k) => t(k)), [t]);
  const form = useWebkitForm<RunnerFormValues>(schema, { defaultValues: { name: '', env: 'dev', reason: '' } });
  const mutation = useCronHubMutation<CronHubAction, Mutation | null | undefined>({ mutationFn: (a, ctx, action) => performAction(a, ctx, action) });
  const { reset: resetMutation } = mutation;
  useEffect(() => {
    if (!open) return;
    form.reset({ name: '', env: 'dev', reason: '' });
    setErrors([]);
    resetMutation();
  }, [open, form, resetMutation]);

  const onSubmit = form.handleSubmit(async (v) => {
    setErrors([]);
    try {
      const result = await mutation.mutateAsync({ kind: 'registerRunner', body: v });
      toast({ title: t('common.saved'), tone: 'success' });
      onRegistered(result?.enrollment_token ?? '', result?.id ? { runnerId: result.id, env: v.env, expiresAt: result.expires_at, reenroll: false } : undefined);
      // Drop the response (it carries the one-time token) from the mutation state right away.
      resetMutation();
      onClose();
    } catch (err) {
      if (isApiError(err) && err.status === 403) setErrors([t('runner.registerForbidden')]);
      else if (isApiError(err) && err.problem.errors?.length) setErrors(applyProblemErrorsToForm(err, form.setError, FIELDS));
      else setErrors([describeCronHubError(err, t)]);
    }
  });

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={t('runner.registerTitle')}
      description={t('runner.registerHint')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
      submitLabel={t('runner.register')}
      onSubmit={onSubmit}
    >
      <FormErrorSummary errors={errors} />
      <FormField label={t('runner.name')} error={form.formState.errors.name?.message} required>
        <Input autoComplete="off" {...form.register('name')} />
      </FormField>
      <FormField label={L.column('env')} error={form.formState.errors.env?.message}>
        <Select {...form.register('env')}>
          <option value="dev">{L.env('dev')}</option>
          <option value="staging">{L.env('staging')}</option>
          <option value="prod">{L.env('prod')}</option>
        </Select>
      </FormField>
      <FormField label={t('common.reason')} description={t('common.reasonHint')} error={form.formState.errors.reason?.message} required>
        <Input autoComplete="off" {...form.register('reason')} />
      </FormField>
    </FormDialog>
  );
}
