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
        case 'rerun': return t('trigger.rerun');
        default: return v;
      }
    };
    const tab = (v: string): string => {
      switch (v) {
        case 'dashboard': return t('tabs.dashboard');
        case 'runners': return t('tabs.runners');
        case 'jobs': return t('tabs.jobs');
        case 'executions': return t('tabs.executions');
        case 'calendar': return t('tabs.calendar');
        case 'settings': return t('tabs.settings');
        default: return v;
      }
    };
    const dashboard = (v: string): string => {
      switch (v) {
        case 'jobs': return t('dashboard.jobs');
        case 'runners': return t('dashboard.runners');
        case 'queued': return t('dashboard.queued');
        case 'running': return t('dashboard.running');
        case 'failed': return t('dashboard.failed');
        case 'succeeded': return t('dashboard.succeeded');
        case 'scheduler_checked_at': return t('dashboard.scheduler_checked_at');
        default: return v;
      }
    };
    const column = (v: string): string => {
      switch (v) {
        case 'name': return t('columns.name');
        case 'env': return t('columns.env');
        case 'enabled': return t('columns.enabled');
        case 'last_seen_at': return t('columns.last_seen_at');
        case 'slug': return t('columns.slug');
        case 'latest_state': return t('columns.latest_state');
        case 'mode': return t('columns.mode');
        case 'schedule': return t('columns.schedule');
        case 'runner_name': return t('columns.runner_name');
        case 'status': return t('columns.status');
        case 'trigger_kind': return t('columns.trigger_kind');
        case 'created_at': return t('columns.created_at');
        case 'attempt_no': return t('columns.attempt_no');
        case 'revision_number': return t('columns.revision_number');
        case 'state': return t('columns.state');
        case 'active': return t('columns.active');
        default: return v;
      }
    };
    const filter = (v: string): string => {
      switch (v) {
        case 'latest_state': return t('filters.latest_state');
        case 'mode': return t('filters.mode');
        case 'env': return t('filters.env');
        case 'q': return t('filters.q');
        case 'status': return t('filters.status');
        case 'trigger_kind': return t('filters.trigger_kind');
        case 'runner_id': return t('filters.runner_id');
        case 'job_id': return t('filters.job_id');
        case 'created_at_after': return t('filters.created_at_after');
        case 'created_at_before': return t('filters.created_at_before');
        case 'enabled': return t('filters.enabled');
        case 'revoked': return t('filters.revoked');
        default: return v;
      }
    };
    const action = (v: string): string => {
      switch (v) {
        case 'history': return t('actions.history');
        case 'disable': return t('actions.disable');
        case 'revoke': return t('actions.revoke');
        case 'reenroll': return t('actions.reenroll');
        case 'cancel': return t('actions.cancel');
        case 'reconcile': return t('actions.reconcile');
        case 'logs': return t('actions.logs');
        case 'open': return t('actions.open');
        case 'approve': return t('actions.approve');
        case 'publish': return t('actions.publish');
        case 'run': return t('actions.run');
        case 'pause': return t('actions.pause');
        case 'resume': return t('actions.resume');
        case 'rollback': return t('actions.rollback');
        case 'revise': return t('actions.revise');
        default: return v;
      }
    };
    const jobField = (v: string): string => {
      switch (v) {
        case 'catalog_id': return t('jobFields.catalog_id');
        case 'catalog_version': return t('jobFields.catalog_version');
        case 'policy_id': return t('jobFields.policy_id');
        case 'policy_version': return t('jobFields.policy_version');
        case 'mode': return t('jobFields.mode');
        case 'target_mode': return t('jobFields.target_mode');
        case 'target_ids': return t('jobFields.target_ids');
        case 'schedule': return t('jobFields.schedule');
        case 'timezone': return t('jobFields.timezone');
        case 'offline_ttl_seconds': return t('jobFields.offline_ttl_seconds');
        default: return v;
      }
    };
    const yesNo = (v: boolean): string => (v ? t('common.yes') : t('common.no'));
    const dateTime = (value: string | null | undefined, timeZone?: string | null) => formatTimestamp(value, { locale, timeZone });
    const number = (value: number | null | undefined) => formatCount(value, locale);
    return { locale, tab, dashboard, column, filter, action, jobField, status, revisionState, mode, env, trigger, yesNo, dateTime, number };
  }, [t, locale]);
}
