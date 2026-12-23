import { useAuth } from '@hieunyit/webkit-core';

/**
 * The shell's scope (`useAuth().scope`, the `?scope=` URL parameter) is a core scope reference
 * `<module>.<type>:<id>`; `/me/permissions?scope=` and the permission cache are keyed by exactly that string, and any
 * other form (a bare uuid) is a 422. The CronHub API takes the plain workspace id as `scope_id`. These helpers are the
 * only place that converts between the two.
 */
export const SCOPE_REF_PREFIX = 'cronhub.cronhub_group:';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The core scope reference of a workspace id ('' for no workspace). */
export function scopeRef(scopeId: string): string {
  return scopeId ? `${SCOPE_REF_PREFIX}${scopeId}` : '';
}

/**
 * The workspace id of a shell scope: the id inside a `cronhub.cronhub_group:<uuid>` reference. A bare uuid (a link
 * from before references were used) is accepted and rewritten to its reference by CronHubShell (`isLegacyScope`). Anything else, such as another
 * plugin's scope the shell still holds, is not a CronHub workspace: ''.
 */
export function scopeIdOf(scope: string | null | undefined): string {
  if (!scope) return '';
  const id = scope.startsWith(SCOPE_REF_PREFIX) ? scope.slice(SCOPE_REF_PREFIX.length) : scope;
  return UUID.test(id) ? id.toLowerCase() : '';
}

/** True for a bare workspace uuid that must be rewritten to its reference before permissions can be loaded. */
export function isLegacyScope(scope: string | null | undefined): boolean {
  return !!scope && !scope.startsWith(SCOPE_REF_PREFIX) && UUID.test(scope);
}

/** The selected workspace id, '' when none (or when the shell holds another plugin's scope). */
export function useScopeId(): string {
  return scopeIdOf(useAuth().scope);
}
