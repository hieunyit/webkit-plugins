/// <reference types="vitest/globals" />
import { canAcknowledgeIncident, canCancelAttempt, canReconcileAttempt, canResolveIncident, canRunJob, reconcileOutcomesFor, runnerActionsFor, approvalBlocked } from './rules';

describe('attempt rules', () => {
  it.each([['queued', true], ['claimed', true], ['running', true], ['cancel_requested', false], ['unknown', false], ['succeeded', false], ['cancelled', false]])('cancel on %s is %s', (status, ok) => {
    expect(canCancelAttempt(status)).toBe(ok);
  });
  it('reconcile only applies to unknown', () => {
    expect(canReconcileAttempt('unknown')).toBe(true);
    expect(canReconcileAttempt('running')).toBe(false);
  });
  it('an attempt that never started can only be cancelled', () => {
    expect(reconcileOutcomesFor({ started_at: null })).toEqual(['cancelled']);
    expect(reconcileOutcomesFor({ started_at: '2026-12-22T00:00:00Z' })).toEqual(['succeeded', 'failed', 'timed_out', 'cancelled']);
  });
});

describe('run rule', () => {
  const job = { active_revision_id: 'a', latest_revision_id: 'a', mode: 'manual' };
  it('needs an active revision', () => expect(canRunJob({ ...job, active_revision_id: null })).toBe(false));
  it('runs the active manual revision', () => expect(canRunJob(job)).toBe(true));
  it('stays available while a newer draft exists', () => expect(canRunJob({ ...job, latest_revision_id: 'b', mode: 'central' })).toBe(true));
  it('does not run an active central job on demand', () => expect(canRunJob({ ...job, mode: 'central' })).toBe(false));
});

describe('runner action rules', () => {
  it('a healthy runner can be disabled, revoked or re-enrolled (recovery of an offline one)', () => expect(runnerActionsFor({ revoked_at: null, disabled_at: null })).toEqual(['disable', 'revoke', 'reenroll']));
  it('a disabled runner can be revoked or re-enrolled, not disabled again', () => expect(runnerActionsFor({ revoked_at: null, disabled_at: 'x' })).toEqual(['revoke', 'reenroll']));
  it('a revoked runner can only be re-enrolled', () => expect(runnerActionsFor({ revoked_at: 'x', disabled_at: null })).toEqual(['reenroll']));
});

describe('incident rules', () => {
  it.each([['open', true], ['acknowledged', false], ['resolved', false]])('acknowledge on %s is %s', (status, ok) => expect(canAcknowledgeIncident(status)).toBe(ok));
  it.each([['open', true], ['acknowledged', true], ['resolved', false]])('resolve on %s is %s', (status, ok) => expect(canResolveIncident(status)).toBe(ok));
});

describe('approvalBlocked', () => {
  const script = { task_kind: 'script' as const, created_by: 'author', script: { version_created_by: 'writer' } as never, root_target_ids: null };
  it('refuses the revision author and the script version author of a script', () => {
    for (const setting of ['forbidden_privileged', 'forbidden'] as const) {
      expect(approvalBlocked(setting, script, 'author')).toBe(true);
      expect(approvalBlocked(setting, script, 'writer')).toBe(true);
      expect(approvalBlocked(setting, script, 'other')).toBe(false);
    }
  });
  it('leaves the decision to the server while the setting, the revision or the user is unknown, and allows by default', () => {
    expect(approvalBlocked(undefined, script, 'author')).toBe(false);
    expect(approvalBlocked('allowed', script, 'author')).toBe(false);
    expect(approvalBlocked('forbidden', undefined, 'author')).toBe(false);
    expect(approvalBlocked('forbidden', script, undefined)).toBe(false);
  });
});
