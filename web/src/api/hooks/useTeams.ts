import { queryOptions, useQuery } from '@tanstack/react-query';
import { listTeams } from '../generated';
import { queryKeys } from '../queryKeys';

/** The query for the user's teams, or for all teams if they are an administrator. */
export const teamsQuery = queryOptions({
  queryKey: queryKeys.teams.list,
  queryFn: ({ signal }) => listTeams({ signal }),
});

/** Fetches the user's teams, or all teams if they are an administrator. */
export function useTeams() {
  return useQuery(teamsQuery);
}
