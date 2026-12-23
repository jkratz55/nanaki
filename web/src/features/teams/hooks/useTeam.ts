import { useQuery } from '@tanstack/react-query';
import { getTeam } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Fetches a team with its members. */
export function useTeam(id: string) {
  return useQuery({
    queryKey: queryKeys.teams.detail(id),
    queryFn: ({ signal }) => getTeam({ path: { id }, signal }),
  });
}
