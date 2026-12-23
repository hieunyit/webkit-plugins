import { useTranslation } from 'react-i18next';
import { VisibleText } from './VisibleText';

/** Read-only source with line numbers; `marked` lines (a secret or hidden-character finding) are highlighted. */
export function ScriptSource({ content, label, marked = [] }: { content: string; label: string; marked?: number[] }) {
  const { t } = useTranslation('cronhub');
  const rows = content.split('\n');
  return (
    <div role="region" aria-label={label} tabIndex={0} className="max-h-[28rem] overflow-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] bg-[var(--wk-subtle)] text-xs">
      <table className="w-full border-collapse font-mono">
        <tbody>
          {rows.map((text, i) => {
            const flagged = marked.includes(i + 1);
            return (
              <tr key={i} data-line={i + 1} className={flagged ? 'bg-[var(--wk-warning-soft)]' : undefined}>
                <th scope="row" className="w-12 select-none border-r border-[var(--wk-border)] px-2 text-right font-normal text-[var(--wk-muted-fg)]">
                  <span className="sr-only">{t('script.lineNumber', { line: i + 1 })}</span>
                  <span aria-hidden="true">{i + 1}</span>
                </th>
                <td className="whitespace-pre px-2"><VisibleText text={text} /></td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
