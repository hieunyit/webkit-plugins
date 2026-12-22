/// <reference types="vitest/globals" />
import { EMPTY_VALUE, formatCount, formatTimestamp, isValidTimeZone } from './format';

describe('formatTimestamp', () => {
  const instant = '2026-12-22T02:00:00Z';

  it('renders in the requested zone and names it', () => {
    const tokyo = formatTimestamp(instant, { locale: 'en', timeZone: 'Asia/Tokyo' });
    const la = formatTimestamp(instant, { locale: 'en', timeZone: 'America/Los_Angeles' });
    expect(tokyo).toMatch(/11:00:00/);
    expect(tokyo).toMatch(/GMT\+9/);
    expect(la).toMatch(/6:00:00/);
    expect(la).toMatch(/PST|GMT-8/);
  });

  it('follows the locale', () => {
    expect(formatTimestamp(instant, { locale: 'vi', timeZone: 'UTC' })).not.toBe(formatTimestamp(instant, { locale: 'en', timeZone: 'UTC' }));
  });

  it('handles empty and invalid input', () => {
    expect(formatTimestamp(null, { locale: 'en' })).toBe(EMPTY_VALUE);
    expect(formatTimestamp('not a date', { locale: 'en' })).toBe('not a date');
  });
});

describe('misc formatting', () => {
  it('formats counts per locale', () => {
    expect(formatCount(1234567, 'en')).toBe('1,234,567');
    expect(formatCount(null, 'en')).toBe(EMPTY_VALUE);
  });
  it('validates IANA zones', () => {
    expect(isValidTimeZone('Asia/Ho_Chi_Minh')).toBe(true);
    expect(isValidTimeZone('Mars/Base')).toBe(false);
    expect(isValidTimeZone('')).toBe(false);
  });
});
