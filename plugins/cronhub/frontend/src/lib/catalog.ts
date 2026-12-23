import type { CatalogItem } from '../api/client';

export interface TaskPolicy {
  task_id: string;
  task_version: string;
  policy_id: string;
  policy_version: string;
}

export const taskPolicyKey = (x: TaskPolicy): string => `${x.task_id}@${x.task_version}|${x.policy_id}@${x.policy_version}`;

/** One entry per advertised task+policy pair (several runners may advertise the same pair). */
export function uniqueTaskPolicies(items: readonly CatalogItem[]): TaskPolicy[] {
  const byKey = new Map<string, TaskPolicy>();
  for (const x of items) {
    const entry = { task_id: x.task_id, task_version: x.task_version, policy_id: x.policy_id, policy_version: x.policy_version };
    byKey.set(taskPolicyKey(entry), entry);
  }
  return [...byKey.values()];
}
