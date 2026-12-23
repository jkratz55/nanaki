import { useQuery } from '@tanstack/react-query';
import { getCapabilities } from '../generated';
import { queryKeys } from '../queryKeys';

/** Fetches what is possible with which kind of instance. Only another version changes it. */
export function useCapabilities() {
  return useQuery({
    queryKey: queryKeys.capabilities,
    queryFn: ({ signal }) => getCapabilities({ signal }),
    staleTime: Infinity,
  });
}
