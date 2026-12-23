import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { getInstanceMetrics } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import type { MetricsRange } from '../detail/metrics/ranges';

const secondMs = 1_000;
/** The Agent measures every 30 seconds, but nobody would see that in a longer range. */
const shortRefreshMs = 30 * secondMs;
const longRefreshMs = 300 * secondMs;

/** Fetches how an instance has been doing, again and again. */
export function useInstanceMetrics(id: string, range: MetricsRange) {
  const query = { range };
  return useQuery({
    queryKey: queryKeys.metrics(id, query),
    queryFn: ({ signal }) => getInstanceMetrics({ path: { id }, query, signal }),
    refetchInterval: range === '1h' ? shortRefreshMs : longRefreshMs,
    placeholderData: keepPreviousData,
  });
}
