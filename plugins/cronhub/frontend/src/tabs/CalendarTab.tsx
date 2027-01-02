import { useMemo, useState } from 'react';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useUrlState } from '@hieunyit/webkit-app';
import { browserTimeZone } from '@hieunyit/webkit-core';
import { Alert, Button, Card, CardContent, DataRegion, Input, Select } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { FilterProblems } from '../components/FilterProblems';
import { CALENDAR_SPANS, dayIn, groupByDay, timeIn, windowUntil, type CalendarJob, type CalendarSpan } from '../lib/calendar';
import { filterProblems, toInstant } from '../lib/filters';
import { useCronHubLabels } from '../lib/labels';
import { jobPath, useCronHubNavigate } from '../lib/nav';
import { MAX_PAGE_SIZE } from '../lib/pages';
import { useScopeId } from '../lib/scope';

// The window start, its length and the job filter live in the URL so a calendar can be shared. The start is a
// `datetime-local` text in the browser's zone; empty means "now when the page was opened".
const URL_SPEC = {
  after: { default: '' },
  span: { default: '7', oneOf: [...CALENDAR_SPANS] },
  job_id: { default: '' },
} as const;

/**
 * Upcoming scheduled runs (cronhub-ui.md line 31): the plugin calendar's preview of what each published central or
 * local job means in its own time zone, as a read-only agenda grouped by day. Each occurrence shows the job's local
 * time and zone name, and UTC. It is a plan, not a record of what ran (executions are listed under Executions), and
 * paused jobs or unreadable schedules are named instead of silently missing. An agenda list (not a month grid) keeps
 * the order meaningful for screen readers and the layout usable on a narrow screen.
 */
export default function CalendarTab() {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const api = useCronHubApi();
  const go = useCronHubNavigate();
  const scopeId = useScopeId();
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [openedAt] = useState(() => new Date());
  const zone = browserTimeZone();
  const start = useMemo(() => {
    const instant = toInstant(url.after);
    return instant ? new Date(instant) : openedAt;
  }, [url.after, openedAt]);
  const from = start.toISOString();
  const until = windowUntil(start, url.span as CalendarSpan).toISOString();

  const calendar = useInfiniteQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'calendar', scopeId, from, until, url.job_id],
    enabled: !!scopeId,
    initialPageParam: from,
    queryFn: ({ pageParam }) => api.GET('/cronhub/calendar', { query: { scope_id: scopeId, from: pageParam, until, job_id: url.job_id || undefined } }),
    getNextPageParam: (last) => (last.has_more ? last.next_from : undefined),
  });
  const jobOptions = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'jobs', 'options', scopeId],
    enabled: !!scopeId,
    queryFn: () => api.GET('/cronhub/jobs', { query: { scope_id: scopeId, page_size: MAX_PAGE_SIZE } }),
  });

  const pages = calendar.data?.pages ?? [];
  const jobs = new Map<string, CalendarJob>(pages.flatMap((p) => p.jobs).map((j) => [j.id, j]));
  const items = pages.flatMap((p) => p.items);
  const groups = groupByDay(items, zone);
  const quiet = [...jobs.values()].filter((j) => j.paused || j.invalid);
  const problems = filterProblems(calendar.error);
  const day = (key: string) => new Intl.DateTimeFormat(L.locale, { dateStyle: 'full', timeZone: zone }).format(new Date(`${key}T12:00:00Z`));
  const labels = { from: t('calendar.start'), until: t('calendar.span'), job_id: t('filters.job_id'), limit: t('calendar.limit') };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-3">
        <label className="grid gap-1 text-sm font-medium">
          {t('calendar.start')}
          <Input type="datetime-local" value={url.after} title={t('filters.timeZoneHint', { zone })} onChange={(e) => setUrl({ after: e.target.value })} className="h-8 w-auto text-[length:var(--wk-text-xs)]" />
        </label>
        <label className="grid gap-1 text-sm font-medium">
          {t('calendar.span')}
          <Select value={url.span} onChange={(e) => setUrl({ span: e.target.value })}>
            {CALENDAR_SPANS.map((s) => <option key={s} value={s}>{t('calendar.days', { count: Number(s) })}</option>)}
          </Select>
        </label>
        <label className="grid gap-1 text-sm font-medium">
          {t('filters.job_id')}
          <Select value={url.job_id} onChange={(e) => setUrl({ job_id: e.target.value })}>
            <option value="">{t('calendar.allJobs')}</option>
            {(jobOptions.data?.items ?? []).filter((j) => j.mode !== 'manual').map((j) => <option key={j.id} value={j.id}>{j.slug}</option>)}
          </Select>
        </label>
      </div>
      <p className="text-xs text-[var(--wk-muted-fg)]">{t('calendar.hint', { zone })}</p>
      <FilterProblems id="cronhub-calendar-filter-problems" problems={problems} labels={labels} />
      {calendar.data?.pages[0]?.jobs_truncated && <Alert variant="warning" role="status">{t('calendar.jobsTruncated')}</Alert>}
      {quiet.length > 0 && (
        <Alert variant="info" role="status">
          <p className="font-medium">{t('calendar.quietTitle')}</p>
          <ul className="list-disc pl-5">
            {quiet.map((j) => <li key={j.id}>{t(j.invalid ? 'calendar.invalidJob' : 'calendar.pausedJob', { slug: j.slug })}</li>)}
          </ul>
        </Alert>
      )}
      <DataRegion
        isLoading={calendar.isLoading}
        error={problems.length > 0 ? null : calendar.error}
        isEmpty={items.length === 0}
        emptyTitle={t('calendar.empty')}
        emptyDescription={t('calendar.emptyHint')}
        onRetry={() => void calendar.refetch()}
      >
        <div className="space-y-4" aria-live="polite">
          {groups.map((g) => (
            <section key={g.day} aria-labelledby={`cronhub-day-${g.day}`}>
              <h3 id={`cronhub-day-${g.day}`} className="pb-1 text-sm font-semibold">{day(g.day)}</h3>
              <ol className="space-y-2">
                {g.items.map((item) => {
                  const job = jobs.get(item.job_id);
                  const jobZone = job?.timezone ?? 'UTC';
                  return (
                    <li key={`${item.job_id}-${item.scheduled_for}`}>
                      <Card>
                        <CardContent className="flex flex-wrap items-center gap-x-4 gap-y-1 py-3 text-sm">
                          <time dateTime={item.scheduled_for} className="font-mono">{timeIn(item.scheduled_for, jobZone, L.locale)}</time>
                          <button type="button" className="underline" onClick={() => go(jobPath(item.job_id))}>{job?.slug ?? t('common.unknownJob')}</button>
                          <span className="text-xs text-[var(--wk-muted-fg)]">
                            {t('calendar.inZone', { zone: jobZone })}
                            {' · '}
                            {t('calendar.utc', { time: timeIn(item.scheduled_for, 'UTC', L.locale) })}
                            {dayIn(item.scheduled_for, jobZone) !== g.day ? ` · ${t('calendar.otherDay', { day: dayIn(item.scheduled_for, jobZone) })}` : ''}
                          </span>
                        </CardContent>
                      </Card>
                    </li>
                  );
                })}
              </ol>
            </section>
          ))}
          {calendar.hasNextPage && (
            <Button variant="secondary" disabled={calendar.isFetchingNextPage} onClick={() => void calendar.fetchNextPage()}>{t('calendar.more')}</Button>
          )}
        </div>
      </DataRegion>
    </div>
  );
}
