export type Tone = 'default' | 'primary' | 'success' | 'warning' | 'danger';

/** Visual tone of a status. The text label always accompanies the tone, so colour is never the only signal. */
export function statusTone(status: string): Tone {
  switch (status) {
    case 'succeeded': return 'success';
    case 'failed':
    case 'timed_out': return 'danger';
    case 'policy_denied':
    case 'unknown':
    case 'cancel_requested':
    case 'missed': return 'warning';
    case 'running':
    case 'claimed':
    case 'queued': return 'primary';
    default: return 'default';
  }
}

export function revisionStateTone(state: string): Tone {
  switch (state) {
    case 'published': return 'success';
    case 'approved': return 'primary';
    case 'submitted': return 'warning';
    case 'rejected': return 'danger';
    default: return 'default';
  }
}

export function severityTone(severity: string): Tone {
  return severity === 'critical' ? 'danger' : severity === 'warning' ? 'warning' : 'default';
}

export function incidentStatusTone(status: string): Tone {
  switch (status) {
    case 'open': return 'danger';
    case 'acknowledged': return 'warning';
    case 'resolved': return 'success';
    default: return 'default';
  }
}
