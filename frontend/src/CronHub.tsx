import { type ReactNode, useEffect, useState } from 'react';
import { cronhub, type Locale, type Message, type Translate } from './i18n';
import { comparePreview, DiscoveryDenied, parseDateTime, previewLimit, type Discovery, type DiscoveryReader, type Job, type Schedule } from './model';
import { badge, Fields, formatTime, Records, type Cell } from './views';
import { ExecutionDetail, RevisionWorkspace, executionStatus } from './operations';
import './styles.css';

const sections = ['jobs', 'executions', 'schedules', 'runners'] as const;
type Section = (typeof sections)[number];
type ReadState = { status: 'loading' | 'denied' | 'error' } | { status: 'ready'; data: Discovery };
const pageSize = 3;

function JobDetail({ job, t, locale, children }: { job: Job; t: Translate; locale: Locale; children: ReactNode }) {
  return <>
    <h2>{job.name}</h2>
    <section className="ch-panel">
      <h3>{t('overview')}</h3>
      <Fields fields={[
        [t('state'), badge(t(job.state), job.state === 'enabled' ? 'positive' : 'neutral')],
        [t('calendar'), <code>{job.calendar}</code>], [t('timezone'), job.timezone],
        [t('nextRun'), formatTime(job.nextAt, locale, job.timezone, t('unavailable'))],
      ]}/>
    </section>
    <section className="ch-panel">
      <h3>{t('revision')}</h3>
      <Fields fields={[
        [t('revision'), job.revision.id], [t('createdAt'), formatTime(job.revision.createdAt, locale, 'UTC', t('unavailable'))],
        [t('author'), job.revision.author], [t('catalog'), job.revision.catalog], [t('note'), job.revision.note],
      ]}/>
    </section>
    {children}
  </>;
}

function ScheduleDetail({ schedule, t, locale }: { schedule: Schedule; t: Translate; locale: Locale }) {
  const preview = schedule.preview;
  const status = preview && comparePreview(preview);
  const time = (value?: string) => formatTime(value, locale, schedule.timezone, t('noOccurrence'));
  return <>
    <h2>{schedule.name}</h2>
    <p>{badge(t('unimported'))}</p>
    <section className="ch-panel">
      <h3>{t('overview')}</h3>
      <Fields fields={[
        [t('source'), t(schedule.source)], [t('ref'), schedule.ref], [t('owner'), schedule.owner],
        [t('runner'), schedule.runner], [t('observedAt'), time(schedule.observedAt)],
        [t('freshness'), badge(t(schedule.freshness), schedule.freshness === 'stale' ? 'warning' : 'neutral')],
        [t('compatibility'), badge(t(schedule.compatibility))],
        [t('calendar'), <code>{schedule.calendar}</code>], [t('timezone'), schedule.timezone],
      ]}/>
    </section>
    <section className="ch-panel">
      <h3>{t('preview')}</h3>
      {preview && status ? <>
        <p>{badge(t(status), status === 'matches' ? 'positive' : 'warning')}</p>
        {status !== 'matches' && <p>{t('review')}</p>}
        <Fields fields={[
          [t('dialect'), preview.dialect], [t('rulesVersion'), preview.rulesVersion], [t('tzdata'), preview.tzdata],
          [t('from'), time(preview.from)], [t('until'), time(preview.until)],
        ]}/>
        {status !== 'invalid' && <Records rows={Array.from({ length: Math.min(previewLimit, Math.max(preview.source.length, preview.proposed.length)) }, (_, index) => {
          const source = preview.source[index];
          const proposed = preview.proposed[index];
          const matches = Boolean(source && proposed && Date.parse(source) === Date.parse(proposed));
          return { id: String(index), cells: [
            [t('position'), index + 1], [t('sourceTime'), time(source)], [t('proposedTime'), time(proposed)],
            [t('result'), badge(t(matches ? 'match' : 'different'), matches ? 'positive' : 'warning')],
          ] };
        })}/>}
      </> : <><p>{t('noPreview')}</p><p>{t('review')}</p></>}
    </section>
  </>;
}

function useDiscovery(reader: DiscoveryReader) {
  const [attempt, setAttempt] = useState(0);
  const [read, setRead] = useState<ReadState>({ status: 'loading' });
  useEffect(() => {
    const controller = new AbortController();
    reader.load(controller.signal).then(
      data => { if (!controller.signal.aborted) setRead({ status: 'ready', data }); },
      error => {
        if (!controller.signal.aborted) setRead({ status: error instanceof DiscoveryDenied ? 'denied' : 'error' });
      },
    );
    return () => controller.abort();
  }, [reader, attempt]);
  return {
    read,
    retry: () => {
      setRead({ status: 'loading' });
      setAttempt(value => value + 1);
    },
  };
}

export function CronHub({ reader, demo = false }: { reader: DiscoveryReader; demo?: boolean }) {
  const [query, setQuery] = useState(() => new URLSearchParams(window.location.search));
  const path = window.location.pathname.split('/').filter(Boolean);
  const navigation = demo ? sections : sections.filter(item => item !== 'executions');
  const section = navigation.find(item => item === path[1]) ?? 'jobs';
  const detail = path[2];
  const locale: Locale = query.get('lang') === 'vi' ? 'vi' : 'en';
  const t: Translate = key => cronhub[locale][key];
  const { read, retry } = useDiscovery(reader);

  useEffect(() => {
    const pop = () => setQuery(new URLSearchParams(window.location.search));
    window.addEventListener('popstate', pop);
    return () => window.removeEventListener('popstate', pop);
  }, []);
  useEffect(() => { document.documentElement.lang = locale; }, [locale]);

  function href(target: Section, search = query, id?: string) {
    const params = search.toString();
    return `/cronhub/${target}${id ? `/${encodeURIComponent(id)}` : ''}${params ? `?${params}` : ''}`;
  }

  function update(values: Record<string, string>, push = false) {
    const search = new URLSearchParams(query);
    for (const [key, value] of Object.entries(values)) {
      if (value) search.set(key, value);
      else search.delete(key);
    }
    const suffix = search.toString();
    window.history[push ? 'pushState' : 'replaceState'](null, '', `${window.location.pathname}${suffix ? `?${suffix}` : ''}`);
    setQuery(search);
  }

  const filterValue = (field: string) => query.get(`${section}-${field}`) ?? '';
  const setFilter = (field: string, value: string) => update({ [`${section}-${field}`]: value, [`${section}-page`]: '' });
  const options: Record<Section, Message[]> = {
    jobs: ['enabled', 'disabled'],
    executions: ['partial', 'unknown', 'succeeded', 'failed', 'policyDenied'],
    runners: ['online', 'offline', 'unreported'],
    schedules: ['user', 'system'],
  };
  const filterFields = section === 'jobs' ? ['q', 'status', 'from', 'through'] : ['q', 'status'];
  const active = filterFields.some(field => filterValue(field));
  const [filtersInitiallyOpen] = useState(active);
  const statusLabel = t(section === 'schedules' ? 'source' : section === 'runners' ? 'connection' : 'state');
  const time = (value: string | null, zone = 'UTC') => formatTime(value, locale, zone, t('unavailable'));

  function list(data: Discovery) {
    const search = filterValue('q').trim().toLocaleLowerCase(locale);
    const status = filterValue('status');
    const nameMatches = (name: string) => name.toLocaleLowerCase(locale).includes(search);
    const stateMatches = (value: string) => !status || status === value;
    let rows: { id: string; cells: Cell[] }[];

    if (section === 'jobs') {
      const from = filterValue('from');
      const through = filterValue('through');
      rows = data.jobs.filter(job => {
        const day = parseDateTime(job.nextAt)?.toISOString().slice(0, 10);
        return nameMatches(job.name) && stateMatches(job.state)
          && (!from || (day !== undefined && day >= from))
          && (!through || (day !== undefined && day <= through));
      }).map(job => {
        const latest = demo ? data.operations?.executions.find(execution => execution.jobId === job.id) : undefined;
        return { id: job.id, cells: [
          [t('name'), <a href={href(section, query, job.id)}>{job.name}</a>],
          [t('state'), badge(t(job.state), job.state === 'enabled' ? 'positive' : 'neutral')],
          [t('calendar'), <><code>{job.calendar}</code><br />{job.timezone}</>],
          [t('revision'), job.revision.id], [t('nextRun'), time(job.nextAt, job.timezone)],
          [t('lastExecution'), latest ? <a href={href('executions', query, latest.id)}>{time(latest.at)}</a> : t('unavailable')],
          [t('result'), latest ? executionStatus(latest.status, t) : t('unavailable')],
        ] };
      });
    } else if (section === 'executions') {
      rows = (data.operations?.executions ?? []).flatMap(execution => {
        const job = data.jobs.find(item => item.id === execution.jobId);
        if (!job || !nameMatches(job.name) || !stateMatches(execution.status)) return [];
        return [{ id: execution.id, cells: [
          [t('name'), <a href={href(section, query, execution.id)}>{job.name}</a>],
          [t('executionAt'), time(execution.at)],
          [t('revisionId'), execution.revisionId], [t('trigger'), t(execution.trigger)],
          [t('result'), executionStatus(execution.status, t)],
        ] }];
      });
    } else if (section === 'runners') {
      rows = data.runners.filter(runner => nameMatches(runner.name) && stateMatches(runner.connection)).map(runner => (
        { id: runner.id, cells: [
          [t('name'), runner.name], [t('uuid'), <code>{runner.id}</code>], [t('environment'), runner.environment],
          [t('lastContact'), time(runner.lastContactAt)], [t('administration'), badge(t(runner.administration))],
          [t('connection'), badge(t(runner.connection), runner.connection === 'online' ? 'positive' : 'neutral')],
        ] }
      ));
    } else {
      rows = data.schedules.filter(schedule => nameMatches(schedule.name) && stateMatches(schedule.source)).map(schedule => (
        { id: schedule.id, cells: [
          [t('name'), <a href={href(section, query, schedule.id)}>{schedule.name}</a>],
          [t('source'), t(schedule.source)], [t('runner'), schedule.runner], [t('owner'), schedule.owner],
          [t('freshness'), <>{badge(t(schedule.freshness), schedule.freshness === 'stale' ? 'warning' : 'neutral')}<br />{time(schedule.observedAt)}</>],
          [t('compatibility'), badge(t(schedule.compatibility))],
          [t('preview'), schedule.preview ? t(comparePreview(schedule.preview)) : t('unavailable')],
        ] }
      ));
    }

    const total = Math.max(1, Math.ceil(rows.length / pageSize));
    const currentPage = Math.max(1, Math.min(total, Number.parseInt(filterValue('page'), 10) || 1));
    function page(value: number) {
      update({ [`${section}-page`]: value > 1 ? String(value) : '' }, true);
    }
    return <>
      <details className="ch-filter-panel" open={filtersInitiallyOpen}>
        <summary>{t('filters')}</summary>
        <div className="ch-filters">
          <label>{t('search')}<input type="search" value={filterValue('q')} onChange={event => setFilter('q', event.target.value)} /></label>
          <label>{statusLabel}
            <select aria-label={statusLabel} value={status} onChange={event => setFilter('status', event.target.value)}>
              <option value="">{t('all')}</option>
              {options[section].map(option => <option key={option} value={option}>{t(option)}</option>)}
            </select>
          </label>
          {section === 'jobs' && <>
            <label>{t('nextFrom')}<input type="date" value={filterValue('from')} onChange={event => setFilter('from', event.target.value)} /></label>
            <label>{t('nextThrough')}<input type="date" value={filterValue('through')} onChange={event => setFilter('through', event.target.value)} /></label>
          </>}
          {active && <button onClick={() => update(Object.fromEntries([...filterFields, 'page'].map(item => [`${section}-${item}`, ''])))}>{t('clear')}</button>}
        </div>
      </details>
      {rows.length ? <div className="ch-panel"><Records rows={rows.slice((currentPage - 1) * pageSize, currentPage * pageSize)} /></div>
        : <p className="ch-panel" role="status">{t((section === 'executions' ? data.operations?.executions.length : data[section].length) ? 'noResults' : 'empty')}</p>}
      {total > 1 && <div className="ch-pagination">
        <button disabled={currentPage === 1} onClick={() => page(currentPage - 1)}>{t('previous')}</button>
        <span role="status">{t('page').replace('{page}', String(currentPage)).replace('{total}', String(total))}</span>
        <button disabled={currentPage === total} onClick={() => page(currentPage + 1)}>{t('next')}</button>
      </div>}
    </>;
  }

  function content(data: Discovery) {
    if (detail && section === 'jobs') {
      const job = data.jobs.find(item => item.id === detail);
      const revisions = demo && job ? data.operations?.jobs[job.id] : undefined;
      const related = demo ? data.operations?.executions.filter(execution => execution.jobId === detail) : undefined;
      return <><a className="ch-back" href={href('jobs')}>{t('backJobs')}</a>
        {job ? <JobDetail job={job} t={t} locale={locale}>
          {revisions && <RevisionWorkspace data={revisions} runners={data.runners} t={t} locale={locale} />}
          <section className="ch-panel"><h3>{t('recentExecutions')}</h3>
            {related?.length ? <ul>{related.map(execution => <li key={execution.id}>
              <a href={href('executions', query, execution.id)}>{time(execution.at)}</a>{' '}
              {executionStatus(execution.status, t)}
            </li>)}</ul> : <p>{t('noLedger')}</p>}
          </section>
        </JobDetail> : <p role="status">{t('missing')}</p>}</>;
    }
    if (detail && section === 'executions') {
      const execution = data.operations?.executions.find(item => item.id === detail);
      const job = execution && data.jobs.find(item => item.id === execution.jobId);
      return <><a className="ch-back" href={href('executions')}>{t('backExecutions')}</a>
        {execution && job ? <ExecutionDetail execution={execution} jobName={job.name}
          jobHref={href('jobs', query, job.id)} t={t} locale={locale} /> : <p role="status">{t('missing')}</p>}</>;
    }
    if (detail && section === 'schedules') {
      const schedule = data.schedules.find(item => item.id === detail);
      return <><a className="ch-back" href={href('schedules')}>{t('backSchedules')}</a>
        {schedule ? <ScheduleDetail schedule={schedule} t={t} locale={locale} /> : <p role="status">{t('missing')}</p>}</>;
    }
    return list(data);
  }

  return <div className="ch-app" lang={locale}>
    <a className="ch-skip" href="#ch-main">{t('skip')}</a>
    <header className="ch-header">
      <div className="ch-header-inner">
        <div><h1>CronHub</h1>{demo && <p>{t('demo')}</p>}</div>
        <label>{t('language')} <select value={locale} onChange={event => update({ lang: event.target.value })}>
          <option value="en" lang="en">English</option><option value="vi" lang="vi">Tiếng Việt</option>
        </select></label>
      </div>
      <nav aria-label={t('navigation')}>{navigation.map(item => (
        <a key={item} href={href(item)} aria-current={item === section ? (detail ? 'location' : 'page') : undefined}>{t(item)}</a>
      ))}</nav>
    </header>
    <main id="ch-main" tabIndex={-1}>
      {!detail && <><h2>{t(section)}</h2><p className="ch-intro">{t(`${section}Intro`)}</p></>}
      {read.status === 'loading' && <p className="ch-panel" role="status">{t('loading')}</p>}
      {read.status === 'denied' && <p className="ch-panel" role="alert">{t('denied')}</p>}
      {read.status === 'error' && <div className="ch-panel"><p role="alert">{t('error')}</p><button onClick={retry}>{t('retry')}</button></div>}
      {read.status === 'ready' && content(read.data)}
    </main>
  </div>;
}
