import { describe, expect, it } from 'vitest';
import { formatDateTime, formatRelative } from './time';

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
