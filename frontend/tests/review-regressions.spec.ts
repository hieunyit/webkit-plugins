import { expect, test } from '@playwright/test';
import { comparePreview, parseDateTime, sameTargetIDs, type Preview } from '../src/model';
import { formatTime } from '../src/views';

test('comparison requires valid evidence inside its half-open window', () => {
  const instants = Array.from({ length: 10 }, (_, minute) =>
    new Date(Date.UTC(2026, 11, 21, 12, minute)).toISOString());
  const preview: Preview = {
    dialect: 'cronhub-5-field', rulesVersion: 1, tzdata: '2026c',
    from: '2026-12-21T12:00:00Z', until: '2026-12-21T12:10:00Z',
    source: instants, proposed: instants,
  };
  expect(comparePreview(preview)).toBe('matches');
  expect(comparePreview({ ...preview, from: '2026-12-21T12:01:00Z' })).toBe('invalid');
  expect(comparePreview({ ...preview, until: '2026-12-21T12:09:00Z' })).toBe('invalid');
  expect(comparePreview({ ...preview, from: preview.until })).toBe('invalid');
  expect(comparePreview({ ...preview, until: 'not a timestamp' })).toBe('invalid');
  expect(comparePreview({ ...preview, source: [...instants.slice(0, 9), 'not a timestamp'] })).toBe('invalid');
});

test('invalid dates and unsupported time zones use the configured fallback', () => {
  expect(parseDateTime('not a timestamp')).toBeUndefined();
  expect(formatTime('not a timestamp', 'en', 'UTC', 'Unavailable')).toBe('Unavailable');
  expect(formatTime('2026-12-21T12:00:00Z', 'en', 'Unknown/Zone', 'Unavailable')).toBe('Unavailable');
});

test('target identity uses IDs, with input order ignored', () => {
  expect(sameTargetIDs(['runner-a', 'runner-b'], ['runner-b', 'runner-a'])).toBe(true);
  expect(sameTargetIDs(['runner-a'], ['runner-b'])).toBe(false);
  expect(sameTargetIDs(['runner-a'], ['runner-a', 'runner-b'])).toBe(false);
});
