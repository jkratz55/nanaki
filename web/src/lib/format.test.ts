import { describe, expect, it } from 'vitest';
import { formatMemory, toWords } from './format';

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
