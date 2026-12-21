import { useState } from 'react';
import type { Locale, Translate } from './i18n';
import { sameTargetIDs } from './model';
import type { Execution, HistoryRevision, RevisionSpec, RevisionWorkspaceData, Runner } from './model';
import { badge, Fields, formatTime } from './views';

type Labels = { t: Translate; locale: Locale };
const zones = ['UTC', 'Asia/Ho_Chi_Minh', 'America/New_York'];

export function executionStatus(status: Execution['status'], t: Translate) {
  return badge(t(status), status === 'succeeded' ? 'positive' : 'warning');
}

function RevisionDiff({ before, after, labels, t }: {
  before: RevisionSpec; after: RevisionSpec; labels: ReadonlyMap<string, string>; t: Translate;
}) {
  const changed = [
    [t('calendar'), before.calendar, after.calendar],
    [t('timezone'), before.timezone, after.timezone],
    [t('catalog'), before.catalogId, after.catalogId],
  ].filter(([, previous, next]) => previous !== next);
  if (!sameTargetIDs(before.targets, after.targets)) {
    const names = new Map<string, number>();
    for (const id of new Set([...before.targets, ...after.targets])) {
      const name = labels.get(id) ?? id;
      names.set(name, (names.get(name) ?? 0) + 1);
    }
    const describe = (ids: readonly string[]) => [...ids].sort().map(id => {
      const name = labels.get(id) ?? id;
      return (names.get(name) ?? 0) > 1 && name !== id ? `${name} (${id})` : name;
    }).join(', ');
    changed.push([t('targets'), describe(before.targets), describe(after.targets)]);
  }
  return changed.length ? <dl className="ch-diff">{changed.map(([label, previous, next]) =>
    <div key={label}><dt>{label}</dt><dd>
      <span><strong>{t('before')}</strong> {previous || t('empty')}</span>
      <span><strong>{t('after')}</strong> {next || t('empty')}</span>
    </dd></div>
  )}</dl> : <p>{t('noChanges')}</p>;
}

function RevisionEditor({ revision, catalog, runners, labels, t }: {
  revision: HistoryRevision; catalog: RevisionWorkspaceData['catalog']; runners: readonly Runner[];
  labels: ReadonlyMap<string, string>; t: Translate;
}) {
  const [draft, setDraft] = useState(revision.spec);
  const [preview, setPreview] = useState<RevisionSpec | null>(null);
  const timezones = Array.from(new Set([revision.spec.timezone, ...zones]));
  const impact = catalog.find(item => item.id === draft.catalogId)?.impact;
  function change(patch: Partial<RevisionSpec>) {
    setDraft(value => ({ ...value, ...patch }));
    setPreview(null);
  }
  return <details className="ch-panel ch-details ch-operations">
    <summary>{t('draftPreview')}</summary>
    <p>{t('draftLocalOnly')}</p>
    <form onSubmit={event => { event.preventDefault(); setPreview(draft); }}>
      <div className="ch-edit-grid">
        <label>{t('calendar')}<input required maxLength={128} value={draft.calendar}
          pattern="\S+(\s+\S+){4}" onChange={event => change({ calendar: event.target.value })} /></label>
        <label>{t('timezone')}<select value={draft.timezone} onChange={event => change({ timezone: event.target.value })}>
          {timezones.map(zone => <option key={zone}>{zone}</option>)}
        </select></label>
        <label>{t('catalog')}<select value={draft.catalogId} onChange={event => change({ catalogId: event.target.value })}>
          {catalog.map(item => <option key={item.id}>{item.id}</option>)}
        </select></label>
      </div>
      {impact && <p>{t(impact)}</p>}
      <fieldset>
        <legend>{t('targets')}</legend>
        {runners.filter(runner => runner.administration === 'registered').map(runner => <label key={runner.id} className="ch-target-check">
          <input type="checkbox" checked={draft.targets.includes(runner.id)} onChange={event => change({
            targets: event.target.checked ? [...draft.targets, runner.id] : draft.targets.filter(id => id !== runner.id),
          })} />
          <span>{runner.name} {badge(t(runner.connection), runner.connection === 'online' ? 'positive' : 'warning')}</span>
        </label>)}
      </fieldset>
      {draft.targets.length === 0 && <p id="ch-target-required">{t('targetRequired')}</p>}
      <button disabled={draft.targets.length === 0} aria-describedby={draft.targets.length ? undefined : 'ch-target-required'}>{t('compareDraft')}</button>
    </form>
    {preview && <div role="status" className="ch-preview-result">
      <h4>{t('draftComparison')}</h4>
      <RevisionDiff before={revision.spec} after={preview} labels={labels} t={t} />
    </div>}
  </details>;
}

export function RevisionWorkspace({ data, runners, t, locale }: Labels & {
  data: RevisionWorkspaceData; runners: readonly Runner[];
}) {
  const current = data.revisions.find(revision => revision.state === 'published');
  const [selectedId, setSelectedId] = useState(data.revisions[0]?.id ?? '');
  const selected = data.revisions.find(revision => revision.id === selectedId);
  const labels = new Map(runners.map(runner => [runner.id, runner.name]));
  return <>
    {current && <RevisionEditor key={current.id} revision={current} catalog={data.catalog} runners={runners} labels={labels} t={t} />}
    <section className="ch-panel">
      <h3>{t('revisionHistory')}</h3>
      {selected ? <>
        <label className="ch-picker">{t('chooseRevision')}
          <select value={selected.id} onChange={event => setSelectedId(event.target.value)}>
            {data.revisions.map(revision => <option key={revision.id} value={revision.id}>{revision.id} · {t(revision.state)}</option>)}
          </select>
        </label>
        {current && current.id !== selected.id && <>
          <h4>{t('changesFromPublished')}</h4>
          <RevisionDiff before={current.spec} after={selected.spec} labels={labels} t={t} />
        </>}
        <h4>{t('approvalTimeline')}</h4>
        {selected.timeline.length ? <ol className="ch-timeline">{selected.timeline.map(event => <li key={event.kind + event.at}>
          <strong>{t(event.kind)}</strong>
          <span>{event.actor} · {formatTime(event.at, locale, 'UTC', t('unavailable'))}</span>
        </li>)}</ol> : <p>{t('empty')}</p>}
      </> : <p>{t('empty')}</p>}
    </section>
  </>;
}

export function ExecutionDetail({ execution, jobName, jobHref, t, locale }: Labels & {
  execution: Execution; jobName: string; jobHref: string;
}) {
  const time = (at: string) => formatTime(at, locale, 'UTC', t('unavailable'));
  return <>
    <h2>{t('executionDetail')} <code>{execution.id}</code></h2>
    <section className="ch-panel">
      <h3>{t('overview')}</h3>
      <Fields fields={[
        [t('name'), <a href={jobHref}>{jobName}</a>], [t('revisionId'), execution.revisionId],
        [t('executionAt'), time(execution.at)], [t('trigger'), t(execution.trigger)],
        [t('result'), executionStatus(execution.status, t)],
      ]} />
    </section>
    <section className="ch-panel">
      <h3>{t('targets')}</h3>
      {execution.targets.length ? <ul className="ch-target-list">{execution.targets.map(target => {
        const latest = target.attempts.at(-1);
        return <li key={target.id}>
          <details className="ch-details">
            <summary><strong>{target.name}</strong>{' '}{latest ? executionStatus(latest.status, t) : t('unavailable')}</summary>
            {latest ? <ol className="ch-attempts">{target.attempts.map(attempt => <li key={attempt.number}>
              <h4>{t('attempt')} {attempt.number}</h4>
              <Fields fields={[
                [t('result'), executionStatus(attempt.status, t)], [t('evidence'), t(attempt.evidence)],
                [t('evidenceAt'), time(attempt.observedAt)],
                [t('logStatus'), t(attempt.logStatus)],
              ]} />
            </li>)}</ol> : <p>{t('empty')}</p>}
          </details>
        </li>;
      })}</ul> : <p>{t('empty')}</p>}
    </section>
  </>;
}
