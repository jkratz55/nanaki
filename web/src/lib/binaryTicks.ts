const mostIntervals = 4;

/**
 * Returns where to put the lines of an axis for bytes, from 0 to at least the largest value.
 * They are powers of two apart, because multiples of a million bytes are odd numbers of MiB.
 */
export function binaryTicks(largest: number): number[] {
  if (largest <= 0) {
    return [0, 1];
  }
  const step = Math.max(1, 2 ** Math.ceil(Math.log2(largest / mostIntervals)));
  const intervals = Math.ceil(largest / step);
  return Array.from({ length: intervals + 1 }, (_, index) => index * step);
}
