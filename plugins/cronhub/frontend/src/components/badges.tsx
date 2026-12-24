import { useTranslation } from 'react-i18next';
import { Badge } from '@hieunyit/webkit-ui';
import { useCronHubLabels } from '../lib/labels';
import { incidentStatusTone, revisionStateTone, severityTone, statusTone } from '../lib/tone';

export function RunStatusBadge({ status }: { status: string }) {
  const L = useCronHubLabels();
  return <Badge dot variant={statusTone(status)}>{L.status(status)}</Badge>;
}

export function RevisionStateBadge({ state }: { state: string }) {
  const L = useCronHubLabels();
  return <Badge dot variant={revisionStateTone(state)}>{L.revisionState(state)}</Badge>;
}

export function SeverityBadge({ severity }: { severity: string }) {
  const L = useCronHubLabels();
  return <Badge dot variant={severityTone(severity)}>{L.severity(severity)}</Badge>;
}

export function IncidentStatusBadge({ status }: { status: string }) {
  const L = useCronHubLabels();
  return <Badge dot variant={incidentStatusTone(status)}>{L.incidentStatus(status)}</Badge>;
}

/** A revision that runs its script as root (ADR 4.3): always a red badge, never only a colour (it has text). */
export function RootBadge() {
  const { t } = useTranslation('cronhub');
  return <Badge variant="danger" data-testid="root-badge">{t('job.script.rootBadge')}</Badge>;
}
