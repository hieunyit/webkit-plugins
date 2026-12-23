import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Badge, Card, CardContent, CardHeader, CardTitle, DataRegion } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi, type Job } from '../api/client';
import { useCronHubLabels } from '../lib/labels';
import { useScopeId } from '../lib/scope';
import type { Tone } from '../lib/tone';

const REFRESH_MS = 15_000;
const TONES: Record<string, Tone> = {
  active: 'success', paused: 'default', pending_handover: 'warning', paused_pending: 'warning', releasing: 'warning', expired: 'danger',
};

/**
 * Where the handover of a Local job stands, machine by machine. Ownership changes without touching the job version,
 * so this is read live (and refreshed) rather than taken from the cached job.
 */
export function LocalOwnersPanel({ job }: { job: Job }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const owners = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'owners', scopeId, job.id],
    enabled: !!scopeId,
    refetchInterval: REFRESH_MS,
    queryFn: () => api.GET('/cronhub/jobs/{id}/owners', { path: { id: job.id }, query: { scope_id: scopeId } }),
  });
  const items = owners.data?.items ?? [];
  return (
    <Card>
      <CardHeader><CardTitle>{t('owners.title')}</CardTitle></CardHeader>
      <CardContent className="space-y-2">
        <p className="text-sm text-[var(--wk-muted-fg)]">{t('owners.hint')}</p>
        <DataRegion isLoading={owners.isLoading} error={owners.error} isEmpty={false} onRetry={() => void owners.refetch()}>
          {items.length === 0 && <p className="text-sm">{t('owners.empty')}</p>}
          <table className="w-full text-sm">
            <thead>
              <tr className="text-left">
                <th className="py-1 font-medium">{t('owners.runner')}</th>
                <th className="py-1 font-medium">{t('owners.state')}</th>
                <th className="py-1 font-medium">{t('owners.validUntil')}</th>
                <th className="py-1 font-medium">{t('owners.confirmed')}</th>
                <th className="py-1 font-medium">{t('owners.pauseAck')}</th>
              </tr>
            </thead>
            <tbody>
              {items.map((o) => (
                <tr key={o.runner_id} data-owner-state={o.state}>
                  <td className="py-1">{o.runner_name}</td>
                  <td className="py-1"><Badge dot variant={TONES[o.state] ?? 'default'}>{t(`owners.states.${o.state}`)}</Badge></td>
                  <td className="py-1">{o.valid_until ? L.dateTime(o.valid_until, job.timezone) : t('owners.notYet')}</td>
                  <td className="py-1">{o.confirmed_at ? L.dateTime(o.confirmed_at, job.timezone) : t('owners.notYet')}</td>
                  <td className="py-1">{o.pause_acked_at ? L.dateTime(o.pause_acked_at, job.timezone) : job.paused_at ? t('owners.notYet') : '-'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </DataRegion>
      </CardContent>
    </Card>
  );
}
