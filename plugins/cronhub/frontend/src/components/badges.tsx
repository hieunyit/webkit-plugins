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
