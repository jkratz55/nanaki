import { useQuery } from '@tanstack/react-query';
import { getInstance } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches everything about an instance. */
export function useInstance(id: string) {
  return useQuery({
    queryKey: queryKeys.instances.detail(id),
    queryFn: ({ signal }) => getInstance({ path: { id }, signal }),
  });
}
