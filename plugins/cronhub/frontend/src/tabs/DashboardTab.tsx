import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Card, CardContent, CardHeader, CardTitle, DataRegion } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { IncidentStatusBadge, RunStatusBadge, SeverityBadge } from '../components/badges';
import { useCronHubLabels } from '../lib/labels';
import { executionPath, jobPath, useCronHubNavigate } from '../lib/nav';
import { useScopeId } from '../lib/scope';

const UPCOMING_HOURS = 24;
const UPCOMING_SHOWN = 5;

/**
 * Home of one workspace (cronhub-ui.md, CH12): is it healthy right now. Open incidents by severity and the runners'
 * connectivity link to the lists that explain them, followed by the latest incidents, the latest failures and the next
 * scheduled runs (the calendar's preview). Every number comes from GET /cronhub/overview for this workspace only, and the
 * counters of the old dashboard stay below as totals.
 */
export default function DashboardTab() {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const scopeId = useScopeId();
  const L = useCronHubLabels();
  const [openedAt] = useState(() => new Date());
  const overview = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'overview', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/overview', { query: { scope_id: scopeId } }),
  });
  const dashboard = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'dashboard', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/dashboard', { query: { scope_id: scopeId } }),
  });
  const upcoming = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'calendar', 'home', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/calendar', {
      query: { scope_id: scopeId, from: openedAt.toISOString(), until: new Date(openedAt.getTime() + UPCOMING_HOURS * 3600_000).toISOString() },
    }),
  });
  const data = overview.data;
  const totals = dashboard.data;
  const link = (to: string, search: Record<string, string>) => go(to, { search });
  const tile = (key: string, value: number, onOpen: () => void, tone?: 'danger' | 'warning') => (
    <Card key={key}>
      <CardHeader><CardTitle>{L.dashboard(key)}</CardTitle></CardHeader>
      <CardContent>
        <button type="button" onClick={onOpen} aria-label={t('home.openList', { label: L.dashboard(key), count: value })}
          className={`text-3xl font-semibold underline-offset-4 hover:underline ${value > 0 && tone === 'danger' ? 'text-[var(--wk-danger)]' : ''}`}>
          {L.number(value)}
        </button>
      </CardContent>
    </Card>
  );
  const jobs = new Map((upcoming.data?.jobs ?? []).map((j) => [j.id, j]));
  const next = (upcoming.data?.items ?? []).slice(0, UPCOMING_SHOWN);
  return (
    <DataRegion isLoading={overview.isLoading} error={overview.error} isEmpty={false} onRetry={() => void overview.refetch()}>
      {data && (
        <div className="space-y-6">
          <section aria-labelledby="cronhub-home-health" className="space-y-3">
            <h2 id="cronhub-home-health" className="text-sm font-semibold">{t('home.health')}</h2>
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
              {tile('open_critical', data.incidents.open_critical, () => link('/cronhub/incidents', { status: 'open', severity: 'critical' }), 'danger')}
              {tile('open_warning', data.incidents.open_warning, () => link('/cronhub/incidents', { status: 'open', severity: 'warning' }))}
              {tile('acknowledged', data.incidents.acknowledged, () => link('/cronhub/incidents', { status: 'acknowledged' }))}
              {tile('online', data.runners.online, () => link('/cronhub/runners', { enabled: 'true' }))}
              {tile('offline', data.runners.offline, () => link('/cronhub/runners', { enabled: 'true' }), 'danger')}
              {tile('unknown', data.runners.unknown, () => link('/cronhub/runners', { enabled: 'true' }))}
              {tile('disabled', data.runners.disabled, () => link('/cronhub/runners', { enabled: 'false' }))}
            </div>
            <p className="text-xs text-[var(--wk-muted-fg)]">{t('home.runnersHint')} {t('home.updated', { time: L.dateTime(data.generated_at) })}</p>
          </section>

          <div className="grid gap-4 lg:grid-cols-2">
            <section aria-labelledby="cronhub-home-incidents">
              <Card>
                <CardHeader><CardTitle id="cronhub-home-incidents">{t('home.latestIncidents')}</CardTitle></CardHeader>
                <CardContent>
                  {data.latest_incidents.length === 0 ? <p className="text-sm text-[var(--wk-muted-fg)]">{t('home.noIncidents')}</p> : (
                    <ul className="space-y-2 text-sm">
                      {data.latest_incidents.map((i) => (
                        <li key={i.id} className="flex flex-wrap items-center gap-2">
                          <SeverityBadge severity={i.severity} /><IncidentStatusBadge status={i.status} />
                          <button type="button" className="underline" onClick={() => link('/cronhub/incidents', { status: i.status, kind: i.kind })}>{i.subject_label}</button>
                          <span className="text-xs text-[var(--wk-muted-fg)]">{L.incidentKind(i.kind)} · {L.dateTime(i.last_seen_at)}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </CardContent>
              </Card>
            </section>
            <section aria-labelledby="cronhub-home-failures">
              <Card>
                <CardHeader><CardTitle id="cronhub-home-failures">{t('home.recentFailures')}</CardTitle></CardHeader>
                <CardContent>
                  {data.recent_failures.length === 0 ? <p className="text-sm text-[var(--wk-muted-fg)]">{t('home.noFailures')}</p> : (
                    <ul className="space-y-2 text-sm">
                      {data.recent_failures.map((f) => (
                        <li key={f.attempt_id} className="flex flex-wrap items-center gap-2">
                          <RunStatusBadge status={f.status} />
                          <button type="button" className="underline" onClick={() => go(executionPath(f.execution_id))}>{f.slug}</button>
                          <span className="text-xs text-[var(--wk-muted-fg)]">{f.runner_name} · {L.dateTime(f.finished_at)}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </CardContent>
              </Card>
            </section>
          </div>

          <section aria-labelledby="cronhub-home-upcoming">
            <Card>
              <CardHeader><CardTitle id="cronhub-home-upcoming">{t('home.upcoming', { hours: UPCOMING_HOURS })}</CardTitle></CardHeader>
              <CardContent>
                {upcoming.isError ? <p role="alert" className="text-sm">{t('home.upcomingFailed')}</p>
                  : next.length === 0 ? <p className="text-sm text-[var(--wk-muted-fg)]">{t('home.noUpcoming')}</p> : (
                    <ol className="space-y-2 text-sm">
                      {next.map((item) => (
                        <li key={`${item.job_id}-${item.scheduled_for}`} className="flex flex-wrap items-center gap-2">
                          <time dateTime={item.scheduled_for} className="font-mono">{L.dateTime(item.scheduled_for, jobs.get(item.job_id)?.timezone)}</time>
                          <button type="button" className="underline" onClick={() => go(jobPath(item.job_id))}>{jobs.get(item.job_id)?.slug ?? t('common.unknownJob')}</button>
                        </li>
                      ))}
                    </ol>
                  )}
                <button type="button" className="mt-3 text-sm underline" onClick={() => go('/cronhub/calendar')}>{t('home.openCalendar')}</button>
              </CardContent>
            </Card>
          </section>

          {totals && (
            <section aria-labelledby="cronhub-home-totals" className="space-y-3">
              <h2 id="cronhub-home-totals" className="text-sm font-semibold">{t('home.totals')}</h2>
              <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                {([
                  ['jobs', L.number(totals.jobs)],
                  ['runners', L.number(totals.runners)],
                  ['queued', L.number(totals.queued)],
                  ['running', L.number(totals.running)],
                  ['failed', L.number(totals.failed)],
                  ['succeeded', L.number(totals.succeeded)],
                  ['scheduler_checked_at', L.dateTime(totals.scheduler_checked_at)],
                ] as const).map(([key, value]) => (
                  <Card key={key}>
                    <CardHeader><CardTitle>{L.dashboard(key)}</CardTitle></CardHeader>
                    <CardContent className="text-2xl font-semibold">{value}</CardContent>
                  </Card>
                ))}
              </div>
            </section>
          )}
        </div>
      )}
    </DataRegion>
  );
}
