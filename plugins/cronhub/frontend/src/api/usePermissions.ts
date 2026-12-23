import { usePermission } from '@hieunyit/webkit-core';
import { scopeRef } from '../lib/scope';

export const CRONHUB_PERMISSIONS = ['read', 'write', 'approve', 'publish', 'run', 'cancel', 'manage', 'logs', 'download'] as const;
export type CronHubPermission = (typeof CRONHUB_PERMISSIONS)[number];

export interface CronHubPermissions {
  /** Permission set is still loading: show a skeleton/neutral state, never "access denied". */
  isLoading: boolean;
  can: Record<CronHubPermission, boolean>;
}

/**
 * Scoped CronHub permissions. The UI only hides or disables actions; the API still enforces them. While permissions
 * load every `can.*` is false and `isLoading` is true so callers can tell "not yet known" from "denied".
 * Without a scope nothing is allowed. `scopeId` is the plain workspace id; core is asked about, and caches the answer
 * under, its scope reference `cronhub.cronhub_group:<id>` (the same string the shell holds as the active scope).
 */
export function useCronHubPermissions(scopeId: string): CronHubPermissions {
  const scopeKey = scopeRef(scopeId);
  const read = usePermission('cronhub:read', scopeKey);
  const write = usePermission('cronhub:write', scopeKey);
  const approve = usePermission('cronhub:approve', scopeKey);
  const publish = usePermission('cronhub:publish', scopeKey);
  const run = usePermission('cronhub:run', scopeKey);
  const cancel = usePermission('cronhub:cancel', scopeKey);
  const manage = usePermission('cronhub:manage', scopeKey);
  const logs = usePermission('cronhub:logs', scopeKey);
  const download = usePermission('cronhub:download', scopeKey);
  const all = { read, write, approve, publish, run, cancel, manage, logs, download };
  const has = Boolean(scopeId);
  const can = Object.fromEntries(
    CRONHUB_PERMISSIONS.map((p) => [p, has && !all[p].isLoading && all[p].allowed]),
  ) as Record<CronHubPermission, boolean>;
  return { isLoading: CRONHUB_PERMISSIONS.some((p) => all[p].isLoading), can };
}
