import { useTranslation } from 'react-i18next';
import type { ExecutionDetail } from '../api/client';
import { useCronHubLabels } from '../lib/labels';
import { buildTimeline } from '../lib/timeline';
import { RunStatusBadge } from './badges';

/**
 * Read-only chronology of an execution as an ordered list (a real `<ol>`, so screen readers announce position and
 * count). Every instant is a `<time>` element naming its zone; status is shown as text through the badge, never as
 * colour alone. Wide values wrap instead of overflowing on small screens.
 */
export function ExecutionTimeline({ detail }: { detail: ExecutionDetail }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const events = buildTimeline(detail);
  return (
    <section aria-labelledby="cronhub-run-timeline" className="space-y-2">
      <h2 id="cronhub-run-timeline" className="text-base font-semibold">{t('run.timeline')}</h2>
      <ol className="space-y-2 border-l border-[var(--wk-border)] pl-4">
        {events.map((e, i) => (
          <li key={`${e.kind}-${e.attemptId ?? 'x'}-${i}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
            <time dateTime={e.at} className="font-mono text-xs">{L.dateTime(e.at)}</time>
            <span>
              {e.runnerName
                ? t(`run.timelineKind.${e.kind}`, { runner: e.runnerName, number: e.attemptNo })
                : t(`run.timelineKind.${e.kind}`)}
            </span>
            {e.kind === 'attempt_finished' && e.status && <RunStatusBadge status={e.status} />}
          </li>
        ))}
      </ol>
      <p className="text-xs text-[var(--wk-muted-fg)]">{t('run.timelineHint')}</p>
    </section>
  );
}
