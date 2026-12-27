import { describeError, isApiError } from '@hieunyit/webkit-core';

export type Translate = (key: string, options?: Record<string, unknown>) => string;

/** HTTP statuses with a dedicated message. The key set is explicit so check:i18n sees every key. */
export function errorStatus(error: unknown): number | undefined {
  return isApiError(error) ? error.status : undefined;
}

/**
 * User-facing message for a failed CronHub write. 403/409/412/415/428 each get their own text (they need different
 * recovery: ask for access, resolve the state conflict, reload the record, report a bug, resend with a version).
 */
export function describeCronHubError(error: unknown, t: Translate): string {
  if (!isApiError(error)) return t('cronhub:errors.generic');
  if (error.isNetworkError) return t('cronhub:errors.network');
  // Stable problem `code`s with their own recovery advice come first; the server's English `detail` is never shown.
  switch (error.code) {
    case 'self_action_forbidden':
      return t('cronhub:errors.selfAction');
    case 'independent_approval_required':
      return t('cronhub:errors.independentApproval');
    case 'idempotency_key_reused':
      return t('cronhub:errors.idempotencyReused');
    case 'invalid_state_transition':
      return t('cronhub:errors.invalidTransition');
    case 'script_version_unchanged':
      return t('cronhub:errors.scriptUnchanged');
    case 'script_archived':
      return t('cronhub:errors.scriptArchived');
    case 'script_revoked':
      return t('cronhub:errors.scriptRevoked');
    case 'script_quota_exceeded':
      return t('cronhub:errors.scriptQuota');
    case 'script_contains_secret':
      return t('cronhub:errors.scriptSecret');
    default:
      break;
  }
  switch (error.status) {
    case 403:
      return error.code === 'reauthentication_required' ? t('cronhub:errors.reauthRequired') : t('cronhub:errors.forbidden');
    case 404:
      return t('cronhub:errors.notFound');
    case 409:
      return t('cronhub:errors.conflict');
    case 412:
      return t('cronhub:errors.stale');
    case 415:
      return t('cronhub:errors.unsupportedMedia');
    case 428:
      return t('cronhub:errors.preconditionRequired');
    case 422:
      return t('cronhub:errors.validation');
    case 429:
      return t('cronhub:errors.rateLimited');
    default:
      // Other codes (rate limits, maintenance, ...) are translated by the shell from the problem code.
      return error.code ? describeError(error).message : t('cronhub:errors.generic');
  }
}

/** A record that is missing or outside the selected scope. Retrying cannot help, so detail pages offer no retry. */
export function isNotFound(error: unknown): boolean {
  return errorStatus(error) === 404;
}
