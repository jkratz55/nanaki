import { useQuery } from '@tanstack/react-query';
import { catalogQueries } from '../catalogQueries';

/** Fetches the environments in which instances can be created. */
export function useEnvironments() {
  return useQuery(catalogQueries.environments);
}
