import { formatNumber } from '@/lib/format';
import { sortedEntries } from './sortedEntries';

/** A line of the tree. A group has no value of its own. */
export interface MemoryProperty {
  name: string;
  value: string | null;
  depth: number;
}

/** Turns nested statistics into the lines of a tree. */
export function memoryProperties(
  stats: Readonly<Record<string, unknown>>,
  depth = 0,
): MemoryProperty[] {
  return sortedEntries(stats).flatMap(([name, value]) =>
    typeof value === 'object' && value !== null
      ? [{ name, value: null, depth }, ...memoryProperties({ ...value }, depth + 1)]
      : [{ name, value: typeof value === 'number' ? formatNumber(value) : String(value), depth }],
  );
}
