import { browserTimeZone, resolveTimeZone } from '@hieunyit/webkit-core';

export const EMPTY_VALUE = '—';

export interface FormatOptions {
  /** BCP 47 locale (the active i18n language). */
  locale: string;
  /** IANA zone to render in; defaults to the browser's. Central jobs pass the job's own zone. */
  timeZone?: string | null;
}

/** Locale date-time that always names its time zone (e.g. "22 Dec 2026, 09:00:00 GMT+7"). */
export function formatTimestamp(value: string | null | undefined, { locale, timeZone }: FormatOptions): string {
  if (!value) return EMPTY_VALUE;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(locale, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    timeZoneName: 'short',
    timeZone: resolveTimeZone(timeZone),
  }).format(date);
}

export function formatCount(value: number | null | undefined, locale: string): string {
  return typeof value === 'number' ? new Intl.NumberFormat(locale).format(value) : EMPTY_VALUE;
}

/** Default zone offered when creating a central job. */
export function defaultTimeZone(): string {
  return browserTimeZone();
}

/** True for IANA zone names the runtime accepts. */
export function isValidTimeZone(zone: string): boolean {
  try {
    new Intl.DateTimeFormat('en', { timeZone: zone });
    return zone.length > 0;
  } catch {
    return false;
  }
}
