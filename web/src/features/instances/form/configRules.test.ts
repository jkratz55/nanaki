import { describe, expect, it } from 'vitest';
import { configKeys } from '@/test/fixtures/catalog';
import { checkConfigValue } from './configRules';

function check(key: string, value: string) {
  const entry = configKeys.find((each) => each.key === key);
  if (entry === undefined) {
    throw new Error(`no such setting: ${key}`);
  }
  return checkConfigValue(entry, value);
}

describe('checkConfigValue', () => {
  it.each([
    ['timeout', '0'],
    ['timeout', '86400'],
    ['maxmemory-policy', 'allkeys-lru'],
    ['notify-keyspace-events', ''],
    ['notify-keyspace-events', 'KEg$'],
    ['cache_mode', 'false'],
  ])('accepts %s "%s"', (key, value) => {
    expect(check(key, value)).toBeNull();
  });

  it.each([
    ['timeout', '', 'Must be a whole number'],
    ['timeout', '007', 'Must be a whole number'],
    ['timeout', '+5', 'Must be a whole number'],
    ['timeout', '1.5', 'Must be a whole number'],
    ['timeout', '-1', 'Must be at least 0'],
    ['timeout', '86401', 'Must be at most 86400'],
    ['maxmemory-policy', 'lru', 'Choose a value'],
    ['notify-keyspace-events', 'KEx', 'Must match ^[KEg$]{0,16}$'],
    ['cache_mode', 'yes', 'Must be on or off'],
  ])('refuses %s "%s"', (key, value, problem) => {
    expect(check(key, value)).toBe(problem);
  });

  it('applies a pattern to the whole value, and leaves those it cannot read to the Portal', () => {
    const text = { ...configKeys[2], valueType: 'string', key: 'x' } as (typeof configKeys)[0];
    expect(checkConfigValue({ ...text, pattern: 'a|b' }, 'ab')).toBe('Must match a|b');
    expect(checkConfigValue({ ...text, pattern: '(?i:a)(?P<n>b)' }, 'c')).toBeNull();
    expect(checkConfigValue({ ...text, pattern: null }, 'a\u0085requirepass b')).toBe(
      'Must be a single line without control characters',
    );
    expect(checkConfigValue({ ...text, pattern: null }, 'x'.repeat(257))).toBe(
      'Must be at most 256 characters long',
    );
  });
});
