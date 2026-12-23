import { describe, expect, it } from 'vitest';
import {
  formatBytes,
  formatCompact,
  formatCount,
  formatMemory,
  formatNumber,
  formatPercent,
  toWords,
} from './format';

describe('formatMemory', () => {
  it.each([
    [512, '512 MiB'],
    [1023, '1,023 MiB'],
    [1024, '1 GiB'],
    [1536, '1.5 GiB'],
    [16_384, '16 GiB'],
  ])('writes %i as %s', (mib, expected) => {
    expect(formatMemory(mib)).toBe(expected);
  });
});

describe('toWords', () => {
  it.each([
    ['RolloutComplete', 'Rollout complete'],
    ['Ready', 'Ready'],
    ['WaitingForStatefulSet', 'Waiting for stateful set'],
    ['', ''],
  ])('turns "%s" into "%s"', (identifier, expected) => {
    expect(toWords(identifier)).toBe(expected);
  });
});

describe('formatBytes', () => {
  it.each([
    [0, '0 B'],
    [0.4, '0.4 B'],
    [1023, '1,023 B'],
    [1024, '1 KiB'],
    [1.5 * 1024 ** 2, '1.5 MiB'],
    [1024 ** 3, '1 GiB'],
    [3000 * 1024 ** 4, '3,000 TiB'],
  ])('writes %d as "%s"', (bytes, expected) => {
    expect(formatBytes(bytes)).toBe(expected);
  });
});

describe('numbers', () => {
  it('are short where there is little space', () => {
    expect([0.25, 999, 12_345, 2_000_000].map(formatCompact)).toEqual([
      '0.25',
      '999',
      '12.3K',
      '2M',
    ]);
  });

  it('are exact elsewhere', () => {
    expect(formatNumber(12_345.678)).toBe('12,345.68');
    expect(formatPercent(0.9954)).toBe('99.5%');
    expect([0, 1, 2000].map((count) => formatCount(count, 'pod'))).toEqual([
      '0 pods',
      '1 pod',
      '2,000 pods',
    ]);
  });
});
