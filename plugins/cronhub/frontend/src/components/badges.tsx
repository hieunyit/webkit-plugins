import { Badge } from '@hieunyit/webkit-ui';
import { useCronHubLabels } from '../lib/labels';
import { revisionStateTone, statusTone } from '../lib/tone';

export function RunStatusBadge({ status }: { status: string }) {
  const L = useCronHubLabels();
  return <Badge dot variant={statusTone(status)}>{L.status(status)}</Badge>;
}

export function RevisionStateBadge({ state }: { state: string }) {
  const L = useCronHubLabels();
  return <Badge dot variant={revisionStateTone(state)}>{L.revisionState(state)}</Badge>;
}
