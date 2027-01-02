import { useTranslation } from 'react-i18next';
import type { JobRevision } from '../api/client';
import { useRunnerNames } from '../hooks/useRunnerNames';
import { diffRevisions } from '../lib/diff';
import { useCronHubLabels } from '../lib/labels';

/** Field-by-field comparison of a revision against the active one; labelled, with both values side by side. */
export function RevisionDiff({ selected, active }: { selected: JobRevision; active: JobRevision }) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  const { name: runner } = useRunnerNames(diffRevisions(selected, active).some((c) => c.field === 'target_ids'));
  const changes = diffRevisions(selected, active, { runner });
  if (!changes.length) return <p className="text-sm">{t('job.noRevisionDiff')}</p>;
  return (
    <table className="w-full text-left text-sm">
      <caption className="pb-2 text-left font-medium">
        {t('job.diffCaption', { selected: selected.revision_number, active: active.revision_number })}
      </caption>
      <thead>
        <tr className="border-b border-[var(--wk-border)]">
          <th scope="col" className="p-2 font-medium">{t('job.diffField')}</th>
          <th scope="col" className="p-2 font-medium">{t('job.diffSelected', { number: selected.revision_number })}</th>
          <th scope="col" className="p-2 font-medium">{t('job.diffActive', { number: active.revision_number })}</th>
        </tr>
      </thead>
      <tbody>
        {changes.map((c) => (
          <tr key={c.field} className="border-b border-[var(--wk-border)]">
            <th scope="row" className="p-2 font-medium">{L.jobField(c.field)}</th>
            <td className="p-2">{c.from || t('common.notSet')}</td>
            <td className="p-2">{c.to || t('common.notSet')}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
