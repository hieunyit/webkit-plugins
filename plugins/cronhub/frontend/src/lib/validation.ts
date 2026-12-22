import { z } from 'zod';
import { isValidTimeZone } from './format';
import type { Translate } from './errors';

/** Audit reason: required, trimmed, one per dialog. */
export function reasonSchema(t: Translate) {
  return z.string().trim().min(1, t('cronhub:validation.reasonRequired')).max(500, t('cronhub:validation.reasonTooLong'));
}

export function reasonFormSchema(t: Translate) {
  return z.object({ reason: reasonSchema(t) });
}
export type ReasonValues = { reason: string };

/** Job editor: task+policy and targets are required; central jobs also need a schedule and an IANA zone. */
export function jobFormSchema(t: Translate, mode: 'create' | 'revise') {
  return z
    .object({
      slug: z.string().trim(),
      env: z.enum(['dev', 'staging', 'prod']),
      task_policy: z.string().min(1, t('cronhub:validation.taskRequired')),
      mode: z.enum(['manual', 'central']),
      target_ids: z.array(z.string()).min(1, t('cronhub:validation.targetsRequired')),
      schedule: z.string().trim(),
      timezone: z.string().trim(),
      reason: reasonSchema(t),
    })
    .superRefine((v, ctx) => {
      if (mode === 'create' && !v.slug) ctx.addIssue({ code: 'custom', path: ['slug'], message: t('cronhub:validation.slugRequired') });
      if (v.mode === 'central') {
        if (!v.schedule) ctx.addIssue({ code: 'custom', path: ['schedule'], message: t('cronhub:validation.scheduleRequired') });
        if (!isValidTimeZone(v.timezone)) ctx.addIssue({ code: 'custom', path: ['timezone'], message: t('cronhub:validation.timezoneInvalid') });
      }
    });
}
export type JobFormValues = z.infer<ReturnType<typeof jobFormSchema>>;

export function runnerFormSchema(t: Translate) {
  return z.object({
    name: z.string().trim().min(1, t('cronhub:validation.nameRequired')),
    env: z.enum(['dev', 'staging', 'prod']),
    service_account_id: z.string().min(1, t('cronhub:validation.serviceAccountRequired')),
    reason: reasonSchema(t),
  });
}
export type RunnerFormValues = z.infer<ReturnType<typeof runnerFormSchema>>;

/** Reconcile an unknown attempt: an explicit outcome (only those the attempt can take) and a required reason. */
export function reconcileFormSchema(t: Translate, allowed: readonly string[]) {
  return z.object({
    outcome: z.string().refine((v) => allowed.includes(v), t('cronhub:validation.outcomeRequired')),
    reason: reasonSchema(t),
  });
}
export type ReconcileFormValues = z.infer<ReturnType<typeof reconcileFormSchema>>;
