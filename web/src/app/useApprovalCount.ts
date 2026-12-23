import { useQuery } from '@tanstack/react-query';
import { listChangeRequests } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { useSession } from './session/useSession';

const filters = { needsApproval: true, pageSize: 1 };

/**
 * Returns how many changes the user could approve now, or undefined as long as that is not
 * known. Only administrators approve changes.
 */
export function useApprovalCount(): number | undefined {
  const { user } = useSession();
  const { data, isError } = useQuery({
    queryKey: queryKeys.changes.list(filters),
    queryFn: ({ signal }) => listChangeRequests({ query: filters, signal }),
    enabled: user.isAdmin,
  });
  return data?.total ?? (user.isAdmin && !isError ? undefined : 0);
}
