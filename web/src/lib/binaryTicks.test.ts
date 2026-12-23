import { expect, it } from 'vitest';
import { binaryTicks } from './binaryTicks';

const mib = 1024 ** 2;

it.each([
  [0, [0, 1]],
  [0.5, [0, 1]],
  [3, [0, 1, 2, 3]],
  [4, [0, 1, 2, 3, 4]],
  [5, [0, 2, 4, 6]],
  [820 * mib, [0, 256 * mib, 512 * mib, 768 * mib, 1024 * mib]],
])('has round numbers up to %d', (largest, expected) => {
  expect(binaryTicks(largest)).toEqual(expected);
});
