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
    // Why an attempt's result is what it is, as the runner reported it (the execution detail's attempt `reason`).
    const reason = (v: string): string => {
      switch (v) {
        case 'kill_switch': return t('reason.kill_switch');
        case 'draining': return t('reason.draining');
        case 'launcher_unavailable': return t('reason.launcher_unavailable');
        case 'config_refused': return t('reason.config_refused');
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
    const taskKind = (v: string): string => {
      switch (v) {
        case 'catalog': return t('taskKind.catalog');
        case 'script': return t('taskKind.script');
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
        case 'scripts': return t('tabs.scripts');
        case 'executions': return t('tabs.executions');
        case 'calendar': return t('tabs.calendar');
        case 'incidents': return t('tabs.incidents');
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
        case 'open_critical': return t('dashboard.open_critical');
        case 'open_warning': return t('dashboard.open_warning');
        case 'acknowledged': return t('dashboard.acknowledged');
        case 'online': return t('dashboard.online');
        case 'offline': return t('dashboard.offline');
        case 'unknown': return t('dashboard.unknown');
        case 'disabled': return t('dashboard.disabled');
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
        case 'reason': return t('columns.reason');
        case 'revision_number': return t('columns.revision_number');
        case 'state': return t('columns.state');
        case 'active': return t('columns.active');
        case 'severity': return t('columns.severity');
        case 'kind': return t('columns.kind');
        case 'subject': return t('columns.subject');
        case 'occurrences': return t('columns.occurrences');
        case 'first_seen_at': return t('columns.first_seen_at');
        case 'last_seen': return t('columns.last_seen');
        case 'interpreter': return t('columns.interpreter');
        case 'latest_version': return t('columns.latest_version');
        case 'digest': return t('columns.digest');
        case 'size': return t('columns.size');
        case 'version_number': return t('columns.version_number');
        case 'author': return t('columns.author');
        case 'archived': return t('columns.archived');
        case 'task': return t('columns.task');
        case 'run_as': return t('columns.run_as');
        default: return v;
      }
    };
    const filter = (v: string): string => {
      switch (v) {
        case 'latest_state': return t('filters.latest_state');
        case 'mode': return t('filters.mode');
        case 'env': return t('filters.env');
        case 'approval_kind': return t('filters.approval_kind');
        case 'task_kind': return t('filters.task_kind');
        case 'run_as': return t('filters.run_as');
        case 'interpreter': return t('filters.interpreter');
        case 'archived': return t('filters.archived');
        case 'q': return t('filters.q');
        case 'status': return t('filters.status');
        case 'trigger_kind': return t('filters.trigger_kind');
        case 'runner_id': return t('filters.runner_id');
        case 'job_id': return t('filters.job_id');
        case 'created_at_after': return t('filters.created_at_after');
        case 'created_at_before': return t('filters.created_at_before');
        case 'enabled': return t('filters.enabled');
        case 'revoked': return t('filters.revoked');
        case 'severity': return t('filters.severity');
        case 'kind': return t('filters.kind');
        case 'last_seen_at_after': return t('filters.last_seen_at_after');
        case 'last_seen_at_before': return t('filters.last_seen_at_before');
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
        case 'acknowledge': return t('actions.acknowledge');
        case 'resolve': return t('actions.resolve');
        case 'addVersion': return t('actions.addVersion');
        case 'archive': return t('actions.archive');
        case 'revokeVersion': return t('actions.revokeVersion');
        case 'view': return t('actions.view');
        case 'diff': return t('actions.diff');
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
        case 'max_run_seconds': return t('jobFields.max_run_seconds');
        case 'memory_max': return t('jobFields.memory_max');
        case 'concurrency_policy': return t('jobFields.concurrency_policy');
        case 'max_parallel': return t('jobFields.max_parallel');
        case 'task_kind': return t('jobFields.task_kind');
        case 'script_version_id': return t('jobFields.script_version_id');
        case 'script_digest': return t('jobFields.script_digest');
        case 'run_as': return t('jobFields.run_as');
        case 'arguments': return t('jobFields.arguments');
        default: return v;
      }
    };
    const severity = (v: string): string => {
      switch (v) {
        case 'critical': return t('incident.severity.critical');
        case 'warning': return t('incident.severity.warning');
        default: return v;
      }
    };
    const incidentStatus = (v: string): string => {
      switch (v) {
        case 'open': return t('incident.status.open');
        case 'acknowledged': return t('incident.status.acknowledged');
        case 'resolved': return t('incident.status.resolved');
        default: return v;
      }
    };
    const incidentKind = (v: string): string => {
      switch (v) {
        case 'attempt_failed': return t('incident.kind.attempt_failed');
        case 'attempt_unknown': return t('incident.kind.attempt_unknown');
        case 'tick_missed': return t('incident.kind.tick_missed');
        case 'runner_offline': return t('incident.kind.runner_offline');
        case 'runner_reenroll_required': return t('incident.kind.runner_reenroll_required');
        case 'local_offline_expired': return t('incident.kind.local_offline_expired');
        case 'pause_unacknowledged': return t('incident.kind.pause_unacknowledged');
        case 'root_new_digest': return t('incident.kind.root_new_digest');
        case 'runner_launcher_unavailable': return t('incident.kind.runner_launcher_unavailable');
        case 'runner_root_withheld': return t('incident.kind.runner_root_withheld');
        default: return v;
      }
    };
    const incidentCause = (v: string): string => {
      switch (v) {
        case 'memory_cap_unknown': return t('incident.cause.memory_cap_unknown');
        case 'deny_root': return t('incident.cause.deny_root');
        case 'root_dir_refused': return t('incident.cause.root_dir_refused');
        case 'root_off': return t('incident.cause.root_off');
        case 'not_reported': return t('incident.cause.not_reported');
        default: return v;
      }
    };
    const capability = (v: string): string => {
      switch (v) {
        case 'task_launcher/1': return t('runner.capability.task_launcher');
        case 'catalog_launcher/1': return t('runner.capability.catalog_launcher');
        case 'managed_script/1': return t('runner.capability.managed_script');
        case 'long_run/1': return t('runner.capability.long_run');
        case 'slots/1': return t('runner.capability.slots');
        case 'local_schedule/1': return t('runner.capability.local_schedule');
        case 'local_overlap/1': return t('runner.capability.local_overlap');
        case 'memory_max/1': return t('runner.capability.memory_max');
        default: return v;
      }
    };
    const catalogModel = (v: string): string => {
      switch (v) {
        case 'launcher': return t('runner.catalogModel.launcher');
        case 'launcher_unavailable': return t('runner.catalogModel.launcher_unavailable');
        case 'in_process_launcher': return t('runner.catalogModel.in_process_launcher');
        case 'in_process': return t('runner.catalogModel.in_process');
        default: return v;
      }
    };
    const yesNo = (v: boolean): string => (v ? t('common.yes') : t('common.no'));
    const dateTime = (value: string | null | undefined, timeZone?: string | null) => formatTimestamp(value, { locale, timeZone });
    const number = (value: number | null | undefined) => formatCount(value, locale);
    return { locale, taskKind, tab, dashboard, column, filter, action, jobField, status, reason, revisionState, mode, env, trigger, yesNo, dateTime, number, severity, incidentStatus, incidentKind, incidentCause, capability, catalogModel };
  }, [t, locale]);
}
