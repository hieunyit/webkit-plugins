import { usePermission } from '@hieunyit/webkit-core';

export const CRONHUB_PERMISSIONS = ['read', 'write', 'approve', 'publish', 'run', 'cancel', 'manage', 'logs'] as const;
export type CronHubPermission = (typeof CRONHUB_PERMISSIONS)[number];

export interface CronHubPermissions {
  /** Permission set is still loading: show a skeleton/neutral state, never "access denied". */
  isLoading: boolean;
  can: Record<CronHubPermission, boolean>;
}

/**
 * Scoped CronHub permissions. The UI only hides or disables actions; the API still enforces them. While permissions
 * load every `can.*` is false and `isLoading` is true so callers can tell "not yet known" from "denied".
 * Without a scope nothing is allowed.
 */
export function useCronHubPermissions(scopeId: string): CronHubPermissions {
  const read = usePermission('cronhub:read', scopeId);
  const write = usePermission('cronhub:write', scopeId);
  const approve = usePermission('cronhub:approve', scopeId);
  const publish = usePermission('cronhub:publish', scopeId);
  const run = usePermission('cronhub:run', scopeId);
  const cancel = usePermission('cronhub:cancel', scopeId);
  const manage = usePermission('cronhub:manage', scopeId);
  const logs = usePermission('cronhub:logs', scopeId);
  const all = { read, write, approve, publish, run, cancel, manage, logs };
  const has = Boolean(scopeId);
  const can = Object.fromEntries(
    CRONHUB_PERMISSIONS.map((p) => [p, has && !all[p].isLoading && all[p].allowed]),
  ) as Record<CronHubPermission, boolean>;
  return { isLoading: CRONHUB_PERMISSIONS.some((p) => all[p].isLoading), can };
}
