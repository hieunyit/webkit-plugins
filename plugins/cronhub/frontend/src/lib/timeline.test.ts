/// <reference types="vitest/globals" />
import type { ExecutionDetail } from '../api/client';
import { buildTimeline } from './timeline';

const detail = (over: Partial<ExecutionDetail> = {}): ExecutionDetail => ({
  id: 'e', scope_id: 's', env: 'prod', job_id: 'j', slug: 'nightly', revision_id: 'r', trigger_kind: 'schedule', scheduled_for_utc: '2026-12-22T01:00:00Z', parent_id: null,
  created_at: '2026-12-22T01:00:05Z',
  targets: [
    { id: 't1', runner_id: 'r1', runner_name: 'b-runner', revision_id: 'r', attempts: [{ id: 'a1', attempt_no: 1, status: 'failed', version: 3, started_at: '2026-12-22T01:00:10Z', finished_at: '2026-12-22T01:02:00Z' }] },
    { id: 't2', runner_id: 'r2', runner_name: 'a-runner', revision_id: 'r', attempts: [{ id: 'a2', attempt_no: 1, status: 'queued', version: 1, started_at: null, finished_at: null }] },
  ],
  ...over,
} as ExecutionDetail);

describe('buildTimeline', () => {
  it('orders the planned instant, creation and each attempt start and finish chronologically', () => {
    expect(buildTimeline(detail()).map((e) => `${e.kind}${e.runnerName ? `:${e.runnerName}` : ''}`)).toEqual([
      'scheduled', 'created', 'attempt_started:b-runner', 'attempt_finished:b-runner',
    ]);
  });

  it('has no start or finish entry for an attempt that never started or finished, and no planned entry for a manual run', () => {
    const events = buildTimeline(detail({ scheduled_for_utc: null, trigger_kind: 'manual' }));
    expect(events.map((e) => e.kind)).not.toContain('scheduled');
    expect(events.some((e) => e.runnerName === 'a-runner')).toBe(false);
  });

  it('keeps simultaneous events in a stable order and carries the attempt status on the finish', () => {
    const same = '2026-12-22T01:00:05Z';
    const events = buildTimeline(detail({
      targets: [
        { id: 't', runner_id: 'r', runner_name: 'z', revision_id: 'r', attempts: [{ id: 'a', attempt_no: 1, status: 'succeeded', version: 2, started_at: same, finished_at: same, reason: null }] },
        { id: 't2', runner_id: 'r2', runner_name: 'a', revision_id: 'r', attempts: [{ id: 'b', attempt_no: 1, status: 'failed', version: 2, started_at: same, finished_at: same, reason: null }] },
      ],
    }));
    expect(events.map((e) => `${e.kind}:${e.runnerName ?? ''}`).slice(1)).toEqual(['created:', 'attempt_started:a', 'attempt_started:z', 'attempt_finished:a', 'attempt_finished:z']);
    expect(events.find((e) => e.kind === 'attempt_finished' && e.runnerName === 'a')?.status).toBe('failed');
  });
});
