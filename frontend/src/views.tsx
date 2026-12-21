import type { ReactNode } from 'react';
import type { Locale } from './i18n';
import { parseDateTime } from './model';

export type Cell = [label: string, content: ReactNode];

export function formatTime(value: string | null | undefined, locale: Locale, timezone: string, fallback: string) {
  const instant = parseDateTime(value);
  if (!instant) return fallback;
  try {
    const formatter = new Intl.DateTimeFormat(locale, { timeZone: timezone, dateStyle: 'medium', timeStyle: 'long' });
    return <time dateTime={instant.toISOString()}>{formatter.format(instant)}</time>;
  } catch (error) {
    if (error instanceof RangeError) return fallback;
    throw error;
  }
}

export function badge(text: string, tone: 'neutral' | 'positive' | 'warning' = 'neutral') {
  return <span className={`ch-badge ch-${tone}`}>{text}</span>;
}

export function Fields({ fields }: { fields: Cell[] }) {
  return <dl className="ch-fields">{fields.map(([label, content]) => (
    <div key={label}><dt>{label}</dt><dd>{content}</dd></div>
  ))}</dl>;
}

export function Records({ rows }: { rows: { id: string; cells: Cell[] }[] }) {
  const columns = rows[0]?.cells ?? [];
  return <>
    <div className="ch-table-wrap"><table>
      <thead><tr>{columns.map(([label]) => <th scope="col" key={label}>{label}</th>)}</tr></thead>
      <tbody>{rows.map(({ id, cells }) => <tr key={id}>
        {cells.map(([label, content], index) => index === 0
          ? <th scope="row" key={label}>{content}</th>
          : <td key={label}>{content}</td>)}
      </tr>)}</tbody>
    </table></div>
    <ul className="ch-record-cards">{rows.map(({ id, cells }) => <li key={id}>
      <Fields fields={cells} />
    </li>)}</ul>
  </>;
}
