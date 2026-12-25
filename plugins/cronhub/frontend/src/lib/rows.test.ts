/// <reference types="vitest/globals" />
import type { Run } from '../api/client';
import { toAttemptRows, toRunRows } from './rows';
import { revisionStateTone, statusTone } from './tone';

const run = (over: Partial<Run>): Run => ({
  id: 'exec-1', job_id: 'j', slug: 's', revision_id: 'r', runner_id: 'n', runner_name: 'n', attempt_id: 'att-1', version: 1,
  status: 'queued', trigger_kind: 'manual', created_at: '2026-01-01T00:00:00Z', started_at: null, finished_at: null, ...over,
});

describe('toRunRows', () => {
  it('keys rows by attempt so attempts of one execution stay distinct', () => {
    const rows = toRunRows([run({ attempt_id: 'a1' }), run({ attempt_id: 'a2' })]);
    expect(rows.map((r) => r.id)).toEqual(['a1', 'a2']);
    expect(rows.every((r) => r.execution_id === 'exec-1')).toBe(true);
  });
});

describe('toAttemptRows', () => {
  it('carries the attempt reason, null when the runner gave none', () => {
    const detail = { targets: [{ runner_id: 'r', runner_name: 'n', attempts: [
      { id: 'a1', attempt_no: 1, status: 'policy_denied', version: 2, started_at: null, finished_at: null, reason: 'config_refused' },
      { id: 'a2', attempt_no: 2, status: 'failed', version: 2, started_at: null, finished_at: null, reason: null },
    ] }] } as unknown as Parameters<typeof toAttemptRows>[0];
    expect(toAttemptRows(detail).map((r) => r.reason)).toEqual(['config_refused', null]);
  });
});

describe('tones', () => {
  it('does not show a policy denial as a plain failure', () => {
    expect(statusTone('policy_denied')).toBe('warning');
    expect(statusTone('failed')).toBe('danger');
    expect(statusTone('succeeded')).toBe('success');
  });
  it('maps revision states', () => {
    expect(revisionStateTone('published')).toBe('success');
    expect(revisionStateTone('draft')).toBe('default');
  });
});
