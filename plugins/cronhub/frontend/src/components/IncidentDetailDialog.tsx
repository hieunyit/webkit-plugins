import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Button, DataRegion, Dialog } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Incident } from '../api/client';
import { useCronHubLabels } from '../lib/labels';
import { executionPath, jobPath, useCronHubNavigate } from '../lib/nav';
import { canAcknowledgeIncident, canResolveIncident } from '../lib/rules';
import { useScopeId } from '../lib/scope';
import { IncidentStatusBadge, SeverityBadge } from './badges';

/**
 * One incident, read fresh from GET /cronhub/incidents/{id} (the list row can be a page old): lifecycle, counts, and
 * links to where to look. The actions hand the freshly read record back so the If-Match is the version just shown.
 */
export function IncidentDetailDialog({ incident, onClose, onAction, canManage }: {
  incident: Incident | null;
  onClose: () => void;
  onAction: (incident: Incident, action: 'acknowledge' | 'resolve') => void;
  canManage: boolean;
}) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const scopeId = useScopeId();
  const detail = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'incident', scopeId, incident?.id],
    enabled: !!scopeId && !!incident,
    queryFn: () => api.GET('/cronhub/incidents/{id}', { path: { id: incident!.id }, query: { scope_id: scopeId } }),
  });
  const data = detail.data;
  const open = (to: string) => { onClose(); go(to); };
  const rows: [string, string][] = data ? [
    [t('incident.fields.kind'), L.incidentKind(data.kind)],
    [t('incident.fields.subject'), data.subject_label],
    ...(data.detail.cause ? [[t('incident.fields.cause'), L.incidentCause(data.detail.cause)] as [string, string]] : []),
    [t('incident.fields.env'), data.env ? L.env(data.env) : t('common.notSet')],
    [t('incident.fields.first_seen_at'), L.dateTime(data.first_seen_at)],
    [t('incident.fields.last_seen_at'), L.dateTime(data.last_seen_at)],
    [t('incident.fields.occurrences'), L.number(data.occurrences)],
    ...(data.acknowledged_at ? [[t('incident.fields.acknowledged_at'), L.dateTime(data.acknowledged_at)] as [string, string]] : []),
    ...(data.resolved_at ? [[t('incident.fields.resolved_at'), `${L.dateTime(data.resolved_at)} (${data.resolution === 'auto' ? t('incident.resolution.auto') : t('incident.resolution.manual')})`] as [string, string]] : []),
  ] : [];
  return (
    <Dialog
      open={!!incident}
      onClose={onClose}
      title={incident ? t('incident.detailTitle', { name: incident.subject_label }) : ''}
      footer={(
        <>
          {data && canManage && canAcknowledgeIncident(data.status) && <Button variant="secondary" onClick={() => onAction(data, 'acknowledge')}>{L.action('acknowledge')}</Button>}
          {data && canManage && canResolveIncident(data.status) && <Button onClick={() => onAction(data, 'resolve')}>{L.action('resolve')}</Button>}
          <Button variant="secondary" onClick={onClose}>{t('common.close')}</Button>
        </>
      )}
    >
      <DataRegion isLoading={detail.isLoading} error={detail.error} isEmpty={false} onRetry={() => void detail.refetch()}>
        {data && (
          <div className="space-y-3 text-sm">
            <div className="flex flex-wrap gap-2"><SeverityBadge severity={data.severity} /><IncidentStatusBadge status={data.status} /></div>
            <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
              {rows.map(([label, value]) => (
                <div key={label} className="contents"><dt className="font-medium">{label}</dt><dd>{value}</dd></div>
              ))}
            </dl>
            <p className="text-xs text-[var(--wk-muted-fg)]">{t('incident.timeHint')}</p>
            <div className="flex flex-wrap gap-3">
              {data.job_id && <Button variant="ghost" size="sm" onClick={() => open(jobPath(data.job_id!))}>{t('incident.openJob')}</Button>}
              {data.detail.execution_id && <Button variant="ghost" size="sm" onClick={() => open(executionPath(data.detail.execution_id!))}>{t('incident.openExecution')}</Button>}
              {data.runner_id && <Button variant="ghost" size="sm" onClick={() => open('/cronhub/runners')}>{t('incident.openRunners')}</Button>}
            </div>
          </div>
        )}
      </DataRegion>
    </Dialog>
  );
}
