import { describe, expect, it } from 'vitest';
import { describeCron, isCron } from './cron';

describe('isCron', () => {
  it.each(['0 */6 * * *', '0  3 * * *', ' 5,10 1-3 * JAN MON '])('accepts %s', (expression) => {
    expect(isCron(expression)).toBe(true);
  });

  it.each(['', '@daily', '0 3 * *', '0 0 3 * * *', 'TZ=UTC 0 3 * * *'])('refuses "%s"', (text) => {
    expect(isCron(text)).toBe(false);
  });
});

describe('describeCron', () => {
  it.each([
    ['* * * * *', 'Every minute'],
    ['*/15 * * * *', 'Every 15 minutes'],
    ['0 * * * *', 'Every hour'],
    ['5 * * * *', 'Every hour, at 05 minutes past'],
    ['0 */6 * * *', 'Every 6 hours'],
    ['30 */6 * * *', 'Every 6 hours, at 30 minutes past'],
    ['0 3 * * *', 'Every day at 03:00 UTC'],
    [' 15 22 * * 0 ', 'Every Sunday at 22:15 UTC'],
    ['0 3 * * 7', 'Every Sunday at 03:00 UTC'],
  ])('puts %s into words', (expression, words) => {
    expect(describeCron(expression)).toBe(words);
  });

  it.each([
    '*/7 * * * *', // 56 and 0 are only 4 minutes apart
    '0 */5 * * *',
    '0 3 1 * *',
    '0 3 * 1 *',
    '0 3 * * 1-5',
    '60 3 * * *',
    '0 24 * * *',
    '',
  ])('says nothing about "%s"', (expression) => {
    expect(describeCron(expression)).toBeNull();
  });
});
