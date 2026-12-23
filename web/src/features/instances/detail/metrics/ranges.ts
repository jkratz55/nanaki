import type { GetInstanceMetricsData } from '@/api/generated';

/** How far the metrics go back, in the terms of the API. */
export type MetricsRange = NonNullable<NonNullable<GetInstanceMetricsData['query']>['range']>;

/** What can be chosen, the shortest first. */
export const ranges: readonly { value: MetricsRange; label: string }[] = [
  { value: '1h', label: '1 hour' },
  { value: '6h', label: '6 hours' },
  { value: '24h', label: '24 hours' },
  { value: '7d', label: '7 days' },
];

/** Reads the range from the address. What makes no sense is the last hour. */
export function parseRange(text: string | null): MetricsRange {
  return ranges.find(({ value }) => value === text)?.value ?? '1h';
}
