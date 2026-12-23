/// <reference types="vitest/globals" />
import { dayIn, groupByDay, timeIn, windowUntil, type CalendarItem } from './calendar';

const item = (at: string, job = 'j1'): CalendarItem => ({ job_id: job, scheduled_for: at, local_time: at });

describe('calendar helpers', () => {
  it('computes the window end by instants', () => {
    expect(windowUntil(new Date('2027-03-12T00:00:00Z'), '7').toISOString()).toBe('2027-03-19T00:00:00.000Z');
    expect(windowUntil(new Date('2027-03-12T00:00:00Z'), '31').toISOString()).toBe('2027-04-12T00:00:00.000Z');
  });

  it('names the calendar day of an instant in a zone, across the date line', () => {
    expect(dayIn('2027-03-12T23:30:00Z', 'UTC')).toBe('2027-03-12');
    expect(dayIn('2027-03-12T23:30:00Z', 'Asia/Ho_Chi_Minh')).toBe('2027-03-13');
    expect(dayIn('2027-03-12T03:00:00Z', 'America/New_York')).toBe('2027-03-11');
  });

  it('groups ordered occurrences by day in the display zone and keeps their order', () => {
    const groups = groupByDay([item('2027-03-12T16:00:00Z'), item('2027-03-12T18:00:00Z', 'j2'), item('2027-03-13T01:00:00Z')], 'Asia/Ho_Chi_Minh');
    expect(groups.map((g) => [g.day, g.items.length])).toEqual([['2027-03-12', 1], ['2027-03-13', 2]]);
    expect(groupByDay([], 'UTC')).toEqual([]);
  });

  it('shows the clock time in the job zone with its DST-aware name', () => {
    expect(timeIn('2027-03-13T07:30:00Z', 'America/New_York', 'en-US')).toMatch(/2:30\s?AM\s?EST/);
    expect(timeIn('2027-03-15T06:30:00Z', 'America/New_York', 'en-US')).toMatch(/2:30\s?AM\s?EDT/);
  });
});
