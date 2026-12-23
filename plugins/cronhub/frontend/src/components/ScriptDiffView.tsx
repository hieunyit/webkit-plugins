import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@hieunyit/webkit-core';
import { Alert, Button } from '@hieunyit/webkit-ui';
import { CRONHUB_QUERY_ROOT, useCronHubApi } from '../api/client';
import { describeCronHubError } from '../lib/errors';
import { parseUnifiedDiff, sideBySide, type DiffLine } from '../lib/scripts';
import { useScopeId } from '../lib/scope';
import { VisibleText } from './VisibleText';

/**
 * Side-by-side diff of two versions of a script, computed on the server. Only for cronhub:write/approve holders (the
 * API answers 403 to the others; the parent does not render this for them). The server limits concurrent diffs, so a
 * 429 is a normal answer: the shell client already waited and retried, and what is left is a plain retry button.
 */
export function ScriptDiffView({ scriptId, from, to }: { scriptId: string; from: number; to: number }) {
  const { t } = useTranslation('cronhub');
  const api = useCronHubApi();
  const scopeId = useScopeId();
  const q = useQuery({
    queryKey: [CRONHUB_QUERY_ROOT, 'script-diff', scopeId, scriptId, from, to],
    enabled: !!scopeId && from > 0 && to > 0 && from !== to,
    retry: false,
    // Immutable versions give an immutable diff, but it is source: never keep it around longer than the view.
    gcTime: 0,
    queryFn: () => api.GET('/cronhub/scripts/{id}/versions/{version}/diff', { path: { id: scriptId, version: to }, query: { scope_id: scopeId, against: from } }),
  });
  if (q.isLoading) return <p role="status">{t('common.loading')}</p>;
  if (q.error) {
    const limited = isApiError(q.error) && q.error.status === 429;
    return (
      <Alert variant={limited ? 'warning' : 'danger'}>
        <p>
          {limited
            ? (isApiError(q.error) && q.error.retryAfterSeconds
              ? t('script.diffBusyAfter', { seconds: q.error.retryAfterSeconds })
              : t('script.diffBusy'))
            : describeCronHubError(q.error, t)}
        </p>
        <Button size="sm" variant="outline" className="mt-2" onClick={() => void q.refetch()}>{t('script.diffRetry')}</Button>
      </Alert>
    );
  }
  const d = q.data;
  if (!d) return null;
  if (d.identical) return <p>{t('script.diffIdentical', { from: d.from_version, to: d.to_version })}</p>;
  const hunks = parseUnifiedDiff(d.diff);
  return (
    <div className="space-y-2">
      <p className="text-sm">{t('script.diffSummary', { from: d.from_version, to: d.to_version, additions: d.additions, deletions: d.deletions })}</p>
      <div role="region" aria-label={t('script.diffRegion', { from: d.from_version, to: d.to_version })} tabIndex={0} className="max-h-[32rem] overflow-auto rounded-[var(--wk-r-2)] border border-[var(--wk-border)] text-xs">
        <table className="w-full table-fixed border-collapse font-mono">
          <caption className="sr-only">{t('script.diffRegion', { from: d.from_version, to: d.to_version })}</caption>
          <thead className="sticky top-0 bg-[var(--wk-surface)]">
            <tr>
              <th scope="col" className="w-10 px-1 text-right font-medium">{t('script.diffOldLine')}</th>
              <th scope="col" className="px-2 text-left font-medium">{t('script.diffVersion', { number: d.from_version })}</th>
              <th scope="col" className="w-10 px-1 text-right font-medium">{t('script.diffNewLine')}</th>
              <th scope="col" className="px-2 text-left font-medium">{t('script.diffVersion', { number: d.to_version })}</th>
            </tr>
          </thead>
          {hunks.map((h, hi) => (
            <tbody key={hi} data-hunk={hi}>
              <tr className="bg-[var(--wk-subtle)]"><td colSpan={4} className="px-2 text-[var(--wk-muted-fg)]">{h.header}</td></tr>
              {sideBySide(h).map((r, ri) => (
                <tr key={ri}>
                  <DiffCells line={r.left} side="left" />
                  <DiffCells line={r.right} side="right" />
                </tr>
              ))}
            </tbody>
          ))}
        </table>
      </div>
    </div>
  );
}

function DiffCells({ line, side }: { line: DiffLine | null; side: 'left' | 'right' }) {
  const { t } = useTranslation('cronhub');
  const tone = !line ? '' : line.kind === 'add' && side === 'right' ? 'bg-[var(--wk-success-soft)]' : line.kind === 'del' && side === 'left' ? 'bg-[var(--wk-danger-soft)]' : '';
  const no = line ? (side === 'left' ? line.oldNo : line.newNo) : null;
  const sign = !line ? '' : line.kind === 'add' && side === 'right' ? '+' : line.kind === 'del' && side === 'left' ? '-' : ' ';
  return (
    <>
      <td className={`select-none px-1 text-right text-[var(--wk-muted-fg)] ${tone}`}>{no ?? ''}</td>
      <td className={`whitespace-pre-wrap break-all px-2 ${tone}`}>
        {line && sign !== ' ' && <span className="sr-only">{sign === '+' ? t('script.diffAdded') : t('script.diffRemoved')}</span>}
        <span aria-hidden="true">{sign}</span>
        {line && <VisibleText text={line.text} />}
      </td>
    </>
  );
}
