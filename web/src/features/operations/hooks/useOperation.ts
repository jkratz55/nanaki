import { useQuery } from '@tanstack/react-query';
import { ApiError } from '@/api/ApiError';
import { isEventStreamOpen } from '@/api/eventStream';
import { getOperation, type Operation } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { isFinished } from '../isFinished';

/** How long the Portal may wait for the end of an operation before it answers. */
const waitSeconds = 20;
const pauseMs = 1_000;
const pauseAfterErrorMs = 5_000;

/**
 * Follows an operation until it has ended. Events say when to look again. Without them, the
 * Portal is asked to answer when there is something new. The result stays in the cache for as
 * long as the application is open.
 */
export function useOperation(id: string) {
  return useQuery({
    queryKey: queryKeys.operations.detail(id),
    queryFn: ({ signal, client, queryKey }) => {
      // The first answer should come at once.
      const isKnown = client.getQueryData(queryKey) !== undefined;
      const query = isKnown && !isEventStreamOpen() ? { wait: waitSeconds } : {};
      return getOperation({ path: { id }, query, signal });
    },
    refetchInterval: ({ state: { data, error } }) => nextLook(data, error),
    gcTime: Infinity,
  });
}

/** Returns when to ask again, in milliseconds, or false for never. */
function nextLook(operation: Operation | undefined, error: Error | null): number | false {
  if (operation !== undefined && isFinished(operation)) {
    return false;
  }
  if (error !== null) {
    return error instanceof ApiError && error.isTransient && pauseAfterErrorMs;
  }
  return !isEventStreamOpen() && pauseMs;
}
