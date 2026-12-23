import { useTranslation } from 'react-i18next';
import { splitVisible } from '../lib/scripts';

/**
 * Text in which space-like characters other than the ASCII space (NBSP U+00A0, U+2000-200A, U+3000, ...) are drawn as
 * a labelled marker. The API accepts them, so a reviewer has to be able to tell them from a normal space (ADR 6.1).
 */
export function VisibleText({ text, hidden = false }: { text: string; hidden?: boolean }) {
  const { t } = useTranslation('cronhub');
  return (
    <>
      {splitVisible(text, hidden).map((part, i) =>
        part.kind === 'text' ? (
          <span key={i}>{part.text}</span>
        ) : (
          <span
            key={i}
            data-space-marker={part.code}
            title={part.hidden ? t('script.hiddenMarker', { code: part.code }) : t('script.spaceMarker', { code: part.code })}
            aria-label={part.hidden ? t('script.hiddenMarker', { code: part.code }) : t('script.spaceMarker', { code: part.code })}
            data-hidden-char={part.hidden ? 'true' : undefined}
            className="mx-px rounded-[var(--wk-r-1)] border border-dashed border-[var(--wk-warning)] bg-[var(--wk-warning-soft)] px-0.5 text-[0.75em] text-[var(--wk-fg)]"
          >
            {part.code}
          </span>
        ),
      )}
    </>
  );
}
