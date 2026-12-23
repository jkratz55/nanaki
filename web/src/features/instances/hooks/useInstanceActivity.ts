import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listInstanceActivity } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches one page of what has happened to an instance, the latest first. */
export function useInstanceActivity(id: string, page: number) {
  return useQuery({
    queryKey: queryKeys.instances.activity(id, page),
    queryFn: ({ signal }) => listInstanceActivity({ path: { id }, query: { page }, signal }),
    placeholderData: keepPreviousData,
  });
}
