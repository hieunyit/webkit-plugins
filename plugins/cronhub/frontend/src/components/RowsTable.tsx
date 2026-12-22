import React from 'react';
import { useTranslation } from 'react-i18next';
import { Badge, Button } from '@hieunyit/webkit-ui';
import { useCronHubLabels } from '../lib/labels';

type Labels = ReturnType<typeof useCronHubLabels>;

export function cellText(c: string, v: unknown, row: object, L: Labels): React.ReactNode {
  if (v === null || v === undefined || v === '') return '—';
  if (typeof v === 'boolean') return <Badge variant={v ? 'success' : 'default'}>{L.yesNo(v)}</Badge>;
  if (c.endsWith('_at')) return L.dateTime(String(v));
  if (c === 'schedule') {
    const tz = (row as { timezone?: string | null }).timezone;
    return `${String(v)}${tz ? ` (${tz})` : ''}`;
  }
  if (c === 'status') return L.status(String(v));
  if (c === 'latest_state' || c === 'state') return L.revisionState(String(v));
  if (c === 'mode') return L.mode(String(v));
  if (c === 'env') return L.env(String(v));
  if (c === 'trigger_kind') return L.trigger(String(v));
  return String(v);
}

/** Interim plain table (replaced by ListPage/DataTable in the lists step). */
export function RowsTable<T extends object>({ items, columns, rowKey, actions, onAction }: {
  items: T[];
  columns: string[];
  rowKey: (row: T) => string;
  actions?: (row: T) => string[];
  onAction?: (row: T, action: string) => void;
}) {
  const { t } = useTranslation('cronhub');
  const L = useCronHubLabels();
  if (!items.length) return <p className="py-6 text-sm text-[var(--wk-muted-fg)]">{t('common.empty')}</p>;
  const hasActions = items.some((row) => (actions?.(row) ?? []).length > 0);
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-sm">
        <thead>
          <tr className="border-b border-[var(--wk-border)]">
            {columns.map((c) => <th className="p-2 font-medium" key={c}>{L.column(c)}</th>)}
            {hasActions && <th className="p-2">{t('common.actions')}</th>}
          </tr>
        </thead>
        <tbody>
          {items.map((row) => (
            <tr key={rowKey(row)} className="border-b border-[var(--wk-border)]">
              {columns.map((c) => <td className="p-2" key={c}>{cellText(c, (row as Record<string, unknown>)[c], row, L)}</td>)}
              {hasActions && (
                <td className="flex gap-2 p-2">
                  {(actions?.(row) ?? []).map((a) => (
                    <Button key={a} size="sm" variant={a === 'revoke' || a === 'cancel' ? 'danger' : 'outline'} onClick={() => onAction?.(row, a)}>
                      {L.action(a)}
                    </Button>
                  ))}
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
