import { isApiError } from '@hieunyit/webkit-core';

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
    default:
      return t('cronhub:errors.generic');
  }
}
