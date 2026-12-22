import { useTranslation } from 'react-i18next';

export interface PreviewRow {
  label: string;
  /** Current value; undefined when the record is new. */
  before?: string;
  after: string;
}

/** What will be submitted, shown before the user commits (plan: preview before submit). */
export function ChangePreview({ title, note, rows }: { title: string; note: string; rows: PreviewRow[] }) {
  const { t } = useTranslation('cronhub');
  return (
    <section aria-label={title} className="space-y-2 rounded-[var(--wk-r-2)] bg-[var(--wk-subtle)] p-3 text-sm">
      <h3 className="font-medium">{title}</h3>
      <p className="text-[var(--wk-muted-fg)]">{note}</p>
      <dl className="grid gap-1">
        {rows.map((r) => (
          <div key={r.label} className="grid gap-1 sm:grid-cols-[10rem_1fr]">
            <dt className="font-medium">{r.label}</dt>
            <dd>
              {r.before !== undefined && r.before !== r.after
                ? t('job.previewChange', { from: r.before || t('common.notSet'), to: r.after || t('common.notSet') })
                : r.after || t('common.notSet')}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}
