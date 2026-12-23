import { describe, expect, it } from 'vitest';
import { formatDateTime, formatDuration, formatRelative } from './time';

const now = Date.parse('2026-07-30T12:00:00Z');

describe('formatRelative', () => {
  it.each([
    ['2026-07-30T12:00:00Z', 'just now'],
    ['2026-07-30T11:59:01Z', 'just now'],
    ['2026-07-30T12:00:30Z', 'just now'], // The clocks are not exactly the same.
    ['2026-07-30T11:59:00Z', '1 minute ago'],
    ['2026-07-30T11:00:01Z', '59 minutes ago'],
    ['2026-07-30T09:00:00+00:00', '3 hours ago'],
    ['2026-07-30T14:00:00+04:00', '2 hours ago'],
    ['2026-07-28T12:00:00Z', '2 days ago'],
    ['2026-05-30T12:00:00Z', '2 months ago'],
    ['2024-07-01T12:00:00Z', '2 years ago'],
    ['2026-07-30T12:05:00Z', 'in 5 minutes'],
  ])('writes %s as "%s"', (at, expected) => {
    expect(formatRelative(at, now)).toBe(expected);
  });
});

describe('formatDateTime', () => {
  it('writes the time in UTC', () => {
    expect(formatDateTime('2026-07-30T14:05:09.123+04:00')).toBe('2026-07-30 10:05:09 UTC');
  });
});

describe('formatDuration', () => {
  it.each([
    [-5_000, '0 s'], // The clocks are not exactly the same.
    [999, '0 s'],
    [59_999, '59 s'],
    [60_000, '1 min 0 s'],
    [142_000, '2 min 22 s'],
    [3_599_000, '59 min 59 s'],
    [3_600_000, '1 h 0 min'],
    [90_061_000, '25 h 1 min'],
  ])('writes %d ms as "%s"', (milliseconds, expected) => {
    expect(formatDuration(milliseconds)).toBe(expected);
  });
});
