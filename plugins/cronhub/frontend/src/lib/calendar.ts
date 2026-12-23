import type { components } from '../../api/schema';

export type Calendar = components['schemas']['Calendar'];
export type CalendarJob = components['schemas']['CalendarJob'];
export type CalendarItem = components['schemas']['CalendarItem'];

export const CALENDAR_SPANS = ['1', '7', '31'] as const;
export type CalendarSpan = (typeof CALENDAR_SPANS)[number];

const DAY_MS = 24 * 60 * 60 * 1000;

/** `until` of a window that starts at `from` and lasts `span` days (an instant arithmetic, not wall-clock days). */
export function windowUntil(from: Date, span: CalendarSpan): Date {
  return new Date(from.getTime() + Number(span) * DAY_MS);
}

export interface DayGroup {
  /** yyyy-mm-dd in the display zone, the stable key of the group. */
  day: string;
  items: CalendarItem[];
}

/** Calendar day (yyyy-mm-dd) of an instant in an IANA zone. */
export function dayIn(instant: string, timeZone: string): string {
  return new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(instant));
}

/** Groups already ordered occurrences by calendar day in the display zone, keeping their order. */
export function groupByDay(items: CalendarItem[], timeZone: string): DayGroup[] {
  const groups: DayGroup[] = [];
  for (const item of items) {
    const day = dayIn(item.scheduled_for, timeZone);
    const last = groups.at(-1);
    if (last && last.day === day) last.items.push(item);
    else groups.push({ day, items: [item] });
  }
  return groups;
}

/** Clock time of an instant in the job's own zone with the zone's short name (for example "02:30 EDT"). */
export function timeIn(instant: string, timeZone: string, locale: string): string {
  return new Intl.DateTimeFormat(locale, { timeZone, hour: '2-digit', minute: '2-digit', timeZoneName: 'short' }).format(new Date(instant));
}
