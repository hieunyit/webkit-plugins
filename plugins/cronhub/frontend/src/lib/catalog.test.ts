/// <reference types="vitest/globals" />
import type { CatalogItem } from '../api/client';
import { driftingTaskVersions, uniqueTaskPolicies } from './catalog';

const A = 'a'.repeat(64);
const B = 'b'.repeat(64);
const item = (runner_id: string, task_id: string, task_version: string, sha256?: string, policy_id = 'std'): CatalogItem => ({
  runner_id, task_id, task_version, policy_id, policy_version: '1', root: false, ...(sha256 ? { sha256 } : {}),
});

describe('driftingTaskVersions', () => {
  it('flags only a task version with two different digests', () => {
    const d = driftingTaskVersions([item('1', 'x', '1', A), item('2', 'x', '1', B), item('1', 'y', '1', A), item('2', 'y', '1', A), item('1', 'x', '2', A)]);
    expect([...d]).toEqual(['x@1|std@1']);
  });
  it('ignores entries without a digest', () => {
    expect(driftingTaskVersions([item('1', 'x', '1', A), item('2', 'x', '1')]).size).toBe(0);
    expect(driftingTaskVersions([item('2', 'x', '1'), item('1', 'x', '1', A)]).size).toBe(0);
    expect(driftingTaskVersions([item('1', 'x', '1'), item('2', 'x', '1')]).size).toBe(0);
  });
  it('does not mix policies of one task version', () => {
    expect(driftingTaskVersions([item('1', 'x', '1', A, 'fast'), item('1', 'x', '1', B, 'slow'), item('2', 'x', '1', A, 'fast')]).size).toBe(0);
    expect([...driftingTaskVersions([item('1', 'x', '1', A, 'fast'), item('2', 'x', '1', B, 'fast')])]).toEqual(['x@1|fast@1']);
  });
  it('does not mix versions of one task', () => {
    expect(driftingTaskVersions([item('1', 'x', '1', A), item('2', 'x', '2', B)]).size).toBe(0);
  });
});

describe('uniqueTaskPolicies drift', () => {
  it('sets drift on the drifting policy pair only', () => {
    const list = uniqueTaskPolicies([item('1', 'x', '1', A, 'std'), item('2', 'x', '1', A, 'fast'), item('3', 'x', '1', B, 'std'), item('1', 'y', '1', A)]);
    expect(list.map((c) => [c.task_id, c.policy_id, c.drift])).toEqual([['x', 'std', true], ['x', 'fast', undefined], ['y', 'std', undefined]]);
  });
});
