import { useQuery } from '@tanstack/react-query';
import { getGitOpsStatus } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

const usualMs = 30_000;
const readingMs = 3_000;

/** Fetches the state of the fleet repository, again and again: no event tells about it. */
export function useGitOpsStatus() {
  return useQuery({
    queryKey: queryKeys.admin.fleetRepo,
    queryFn: ({ signal }) => getGitOpsStatus({ signal }),
    // While the Portal is reading everything, somebody is probably waiting for the result.
    refetchInterval: ({ state }) => (state.data?.indexedCommit === null ? readingMs : usualMs),
  });
}
