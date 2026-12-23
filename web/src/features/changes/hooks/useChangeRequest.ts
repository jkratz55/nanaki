import { useQuery } from '@tanstack/react-query';
import { getChangeRequest } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches everything about a change request. */
export function useChangeRequest(id: string) {
  return useQuery({
    queryKey: queryKeys.changes.detail(id),
    queryFn: ({ signal }) => getChangeRequest({ path: { id }, signal }),
  });
}
