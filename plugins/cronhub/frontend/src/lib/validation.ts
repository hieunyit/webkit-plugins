import { z } from 'zod';
import { isValidTimeZone } from './format';
import type { Translate } from './errors';
import { RUN_AS_PATTERN } from './scriptJobs';
import { isValidMemoryInput } from './memory';

/** Audit reason: required, trimmed, one per dialog. */
export function reasonSchema(t: Translate) {
  return z.string().trim().min(1, t('cronhub:validation.reasonRequired')).max(500, t('cronhub:validation.reasonTooLong'));
}

export function reasonFormSchema(t: Translate) {
  return z.object({ reason: reasonSchema(t) });
}
export type ReasonValues = { reason: string };

/** Job editor: task+policy and targets are required; central and local jobs also need a schedule and an IANA zone. */
export function jobFormSchema(t: Translate, mode: 'create' | 'revise') {
  return z
    .object({
      slug: z.string().trim(),
      env: z.enum(['dev', 'staging', 'prod']),
      // catalog (the default) needs task_policy; script needs script_version_id and run_as (checked below).
      task_kind: z.enum(['catalog', 'script']),
      task_policy: z.string(),
      script_id: z.string(),
      script_version_id: z.string(),
      run_as: z.string(),
      // Typed text by parameter name; converted to typed values on submit.
      arguments: z.record(z.string(), z.string()),
      mode: z.enum(['manual', 'central', 'local']),
      target_ids: z.array(z.string()).min(1, t('cronhub:validation.targetsRequired')),
      schedule: z.string().trim(),
      timezone: z.string().trim(),
      // Offline validity of a Local job, in minutes (the API stores seconds, 5 to 240 minutes).
      offline_minutes: z.string().trim(),
      // Run maximum in minutes (the API stores seconds, 60 to 21600). Empty keeps the server default (or, for a new
      // revision, the latest revision's value).
      max_run_minutes: z.string().trim(),
      // Memory limit of a script job's task unit ("4G", "512M"); empty is the machine default (80 % of its RAM). The
      // task unit is limited to the smaller of this and the machine's own cap.
      memory_max: z.string().trim(),
      // Overlap policy (managed-scripts ADR 3.1): what a due run does when its machine is busy with this job.
      concurrency_policy: z.enum(['skip', 'queue', 'parallel']),
      max_parallel: z.string().trim(),
      reason: reasonSchema(t),
    })
    .superRefine((v, ctx) => {
      if (v.task_kind === 'catalog' && !v.task_policy) ctx.addIssue({ code: 'custom', path: ['task_policy'], message: t('cronhub:validation.taskRequired') });
      if (v.task_kind === 'script') {
        if (!v.script_id) ctx.addIssue({ code: 'custom', path: ['script_id'], message: t('cronhub:validation.scriptRequired') });
        else if (!v.script_version_id) ctx.addIssue({ code: 'custom', path: ['script_version_id'], message: t('cronhub:validation.scriptVersionRequired') });
        if (!v.run_as) ctx.addIssue({ code: 'custom', path: ['run_as'], message: t('cronhub:validation.runAsRequired') });
        else if (!RUN_AS_PATTERN.test(v.run_as)) ctx.addIssue({ code: 'custom', path: ['run_as'], message: t('cronhub:validation.runAsInvalid') });
      }
      if (v.max_run_minutes !== '' && (!/^\d+$/.test(v.max_run_minutes) || Number(v.max_run_minutes) < 1 || Number(v.max_run_minutes) > 360)) {
        ctx.addIssue({ code: 'custom', path: ['max_run_minutes'], message: t('cronhub:validation.maxRunInvalid') });
      }
      if (v.task_kind === 'script' && !isValidMemoryInput(v.memory_max)) {
        ctx.addIssue({ code: 'custom', path: ['memory_max'], message: t('cronhub:validation.memoryMaxInvalid') });
      }
      if (v.concurrency_policy === 'parallel' && (!/^\d+$/.test(v.max_parallel) || Number(v.max_parallel) < 2 || Number(v.max_parallel) > 8)) {
        ctx.addIssue({ code: 'custom', path: ['max_parallel'], message: t('cronhub:validation.maxParallelInvalid') });
      }
      if (mode === 'create' && !v.slug) ctx.addIssue({ code: 'custom', path: ['slug'], message: t('cronhub:validation.slugRequired') });
      if (v.mode === 'local') {
        const minutes = Number(v.offline_minutes);
        if (!/^\d+$/.test(v.offline_minutes) || minutes < 5 || minutes > 240) {
          ctx.addIssue({ code: 'custom', path: ['offline_minutes'], message: t('cronhub:validation.offlineInvalid') });
        }
      }
      if (v.mode === 'central' || v.mode === 'local') {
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

/** Script editor. Name and slug only exist when creating; the source is also bounded here so the user learns before the round trip. */
export function scriptFormSchema(t: Translate, mode: 'create' | 'version') {
  return z
    .object({
      slug: z.string().trim(),
      name: z.string().trim(),
      description: z.string(),
      interpreter: z.enum(['bash', 'sh', 'python3']),
      content: z.string().min(1, t('cronhub:validation.contentRequired')).refine((v) => new TextEncoder().encode(v).length <= 262144, t('cronhub:validation.contentTooLarge')),
      reason: reasonSchema(t),
    })
    .superRefine((v, ctx) => {
      if (mode !== 'create') return;
      if (!v.slug) ctx.addIssue({ code: 'custom', path: ['slug'], message: t('cronhub:validation.slugRequired') });
      if (!v.name) ctx.addIssue({ code: 'custom', path: ['name'], message: t('cronhub:validation.nameRequired') });
    });
}
export type ScriptFormValues = z.infer<ReturnType<typeof scriptFormSchema>>;
