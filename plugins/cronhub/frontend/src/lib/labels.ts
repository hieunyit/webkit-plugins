import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { formatCount, formatTimestamp } from './format';

/**
 * Display helpers bound to the active language. Every enum label is an explicit, literal i18n key (no
 * `t(`prefix.${value}`)`), so check:i18n sees it; an unknown server value falls back to the raw text.
 */
export function useCronHubLabels() {
  const { t, i18n } = useTranslation('cronhub');
  const locale = i18n.language || 'vi';
  return useMemo(() => {
    const status = (v: string): string => {
      switch (v) {
        case 'queued': return t('status.queued');
        case 'claimed': return t('status.claimed');
        case 'running': return t('status.running');
        case 'cancel_requested': return t('status.cancel_requested');
        case 'unknown': return t('status.unknown');
        case 'succeeded': return t('status.succeeded');
        case 'failed': return t('status.failed');
        case 'timed_out': return t('status.timed_out');
        case 'cancelled': return t('status.cancelled');
        case 'policy_denied': return t('status.policy_denied');
        case 'missed': return t('status.missed');
        case 'skipped_maintenance': return t('status.skipped_maintenance');
        case 'skipped_overlap': return t('status.skipped_overlap');
        default: return v;
      }
    };
    const revisionState = (v: string): string => {
      switch (v) {
        case 'draft': return t('revisionState.draft');
        case 'submitted': return t('revisionState.submitted');
        case 'approved': return t('revisionState.approved');
        case 'rejected': return t('revisionState.rejected');
        case 'published': return t('revisionState.published');
        default: return v;
      }
    };
    const mode = (v: string): string => {
      switch (v) {
        case 'manual': return t('mode.manual');
        case 'central': return t('mode.central');
        case 'local': return t('mode.local');
        default: return v;
      }
    };
    const env = (v: string): string => {
      switch (v) {
        case 'dev': return t('env.dev');
        case 'staging': return t('env.staging');
        case 'prod': return t('env.prod');
        default: return v;
      }
    };
    const trigger = (v: string): string => {
      switch (v) {
        case 'schedule': return t('trigger.schedule');
        case 'manual': return t('trigger.manual');
        default: return v;
      }
    };
    const yesNo = (v: boolean): string => (v ? t('common.yes') : t('common.no'));
    const dateTime = (value: string | null | undefined, timeZone?: string | null) => formatTimestamp(value, { locale, timeZone });
    const number = (value: number | null | undefined) => formatCount(value, locale);
    return { locale, status, revisionState, mode, env, trigger, yesNo, dateTime, number };
  }, [t, locale]);
}
