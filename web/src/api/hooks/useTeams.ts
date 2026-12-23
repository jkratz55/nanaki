import { useQuery } from '@tanstack/react-query';
import { listTeams } from '../generated';
import { queryKeys } from '../queryKeys';

/** Fetches the user's teams, or all teams if they are an administrator. */
export function useTeams() {
  return useQuery({
    queryKey: queryKeys.teams.list,
    queryFn: ({ signal }) => listTeams({ signal }),
  });
}
