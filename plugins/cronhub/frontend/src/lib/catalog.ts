import type { CatalogItem } from '../api/client';

export interface TaskPolicy {
  task_id: string;
  task_version: string;
  policy_id: string;
  policy_version: string;
  /** Runners that advertise this task version report different executable digests (advisory). Absent when not. */
  drift?: true;
}

export const taskPolicyKey = (x: TaskPolicy): string => `${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`;

/** One catalog entry across runners: task@version and policy@version (two policies of a task are different entries). */
export const entryKey = (x: Pick<CatalogItem, 'task_id' | 'task_version' | 'policy_id' | 'policy_version'>): string => `${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`;

/**
 * The entries (task@version with policy@version) for which the runners report more than one executable digest: the binary
 * differs between runners. One pass, one set per task version. Entries without a digest (the runner does not report
 * one) take no part, so a fleet that only partly reports is never flagged for what is not known. Advisory, like the
 * digest itself.
 */
export function driftingTaskVersions(items: readonly CatalogItem[]): Set<string> {
  const first = new Map<string, string>();
  const drifting = new Set<string>();
  for (const x of items) {
    if (!x.sha256) continue;
    const key = entryKey(x);
    const seen = first.get(key);
    if (seen === undefined) first.set(key, x.sha256);
    else if (seen !== x.sha256) drifting.add(key);
  }
  return drifting;
}

/** One entry per advertised task+policy pair (several runners may advertise the same pair). */
export function uniqueTaskPolicies(items: readonly CatalogItem[]): TaskPolicy[] {
  const drifting = driftingTaskVersions(items);
  const byKey = new Map<string, TaskPolicy>();
  for (const x of items) {
    const entry: TaskPolicy = { task_id: x.task_id, task_version: x.task_version, policy_id: x.policy_id, policy_version: x.policy_version };
    if (drifting.has(entryKey(x))) entry.drift = true;
    byKey.set(taskPolicyKey(entry), entry);
  }
  return [...byKey.values()];
}
