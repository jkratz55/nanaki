import { useQuery } from '@tanstack/react-query';
import { listChangeRequests } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches the change request that created an instance. It is always the first. */
export function useCreation(instanceId: string) {
  const query = { instanceId, sort: 'createdAt', pageSize: 1 } as const;
  return useQuery({
    queryKey: queryKeys.changes.list(query),
    queryFn: ({ signal }) => listChangeRequests({ query, signal }),
    select: ({ items: [first] }) => (first?.type === 'create' ? first : null),
  });
}
