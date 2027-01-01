// Which actions the backend accepts in which state. These mirror the server rules (backend/internal/ledger/state.go,
// control_jobs.go, control_binding.go) so the UI offers only actions that can succeed; the API stays the authority.
import type { Job, JobRevision, Runner, Settings } from '../api/client';

/** An attempt can be cancelled while it is queued or claimed (cancelled at once) or running (cancel requested). */
export const CANCELLABLE_STATUSES = ['queued', 'claimed', 'running'] as const;
export const canCancelAttempt = (status: string): boolean => (CANCELLABLE_STATUSES as readonly string[]).includes(status);

/** Outcomes an operator may record for an attempt left unknown (POST /cronhub/attempts/{id}/reconcile). */
export const RECONCILE_OUTCOMES = ['succeeded', 'failed', 'timed_out', 'cancelled'] as const;
export type ReconcileOutcome = (typeof RECONCILE_OUTCOMES)[number];

export const canReconcileAttempt = (status: string): boolean => status === 'unknown';

/** An attempt that never started (no `started_at`) can only be recorded as cancelled; the server answers 409 otherwise. */
export function reconcileOutcomesFor(attempt: { started_at: string | null }): readonly ReconcileOutcome[] {
  return attempt.started_at ? RECONCILE_OUTCOMES : ['cancelled'];
}

/**
 * Run needs an active (published) revision. A newer draft does not remove it: the active revision keeps running
 * until another one is published. The job only reports the latest revision's mode, so while a newer draft exists the
 * active revision's mode is unknown here and the server (409) decides; otherwise only manual jobs run on demand.
 */
export function canRunJob(job: Pick<Job, 'active_revision_id' | 'latest_revision_id' | 'mode'>): boolean {
  if (!job.active_revision_id) return false;
  return job.latest_revision_id !== job.active_revision_id || job.mode === 'manual';
}

export type RunnerActionId = 'disable' | 'revoke' | 'reenroll';

/**
 * Runner actions valid for the runner's state: no disable on a disabled or revoked runner, no revoke on a revoked one.
 * Re-enroll is always offered: it revokes the credential, clears both marks and issues a new token, so it brings a
 * disabled or revoked runner back and also recovers a runner that is enabled but offline or whose host lost its
 * credential (the installer says "if CronHub shows it Offline, use Re-enroll").
 */
export function runnerActionsFor(runner: Pick<Runner, 'revoked_at' | 'disabled_at'>): RunnerActionId[] {
  const out: RunnerActionId[] = [];
  if (!runner.revoked_at && !runner.disabled_at) out.push('disable');
  if (!runner.revoked_at) out.push('revoke');
  out.push('reenroll');
  return out;
}

/** Acknowledge needs an open incident; resolve any unresolved one (the server answers 409 otherwise). */
export const canAcknowledgeIncident = (status: string): boolean => status === 'open';
export const canResolveIncident = (status: string): boolean => status === 'open' || status === 'acknowledged';

type ApprovalRevision = Pick<JobRevision, 'task_kind' | 'created_by' | 'script' | 'root_target_ids'>;

/**
 * Whether the workspace setting self_approval refuses an approval by this user (the server's rule, control_approval.go):
 * an independent approver wrote neither the revision nor its script version. forbidden_privileged asks for one only on
 * a script, or a catalog entry that runs as root. False while either side is unknown: the server decides.
 */
export function approvalBlocked(setting: Settings['self_approval'] | undefined, revision: ApprovalRevision | undefined, userId: string | undefined): boolean {
  if (!setting || setting === 'allowed' || !revision || !userId) return false;
  const script = revision.task_kind === 'script';
  if (setting === 'forbidden_privileged' && !script && !revision.root_target_ids?.length) return false;
  return revision.created_by === userId || (script && revision.script?.version_created_by === userId);
}
