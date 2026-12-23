import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listInstances, type ListInstancesData } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches one page of the instances. The page before stays until it has arrived. */
export function useInstances(query: NonNullable<ListInstancesData['query']>) {
  return useQuery({
    queryKey: queryKeys.instances.list(query),
    queryFn: ({ signal }) => listInstances({ query, signal }),
    placeholderData: keepPreviousData,
  });
}
