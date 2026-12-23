import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listChangeRequests, type ListChangeRequestsData } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches a page of the change requests. The previous one stays until the next has arrived. */
export function useChangeRequests(query: NonNullable<ListChangeRequestsData['query']>) {
  return useQuery({
    queryKey: queryKeys.changes.list(query),
    queryFn: ({ signal }) => listChangeRequests({ query, signal }),
    placeholderData: keepPreviousData,
  });
}
