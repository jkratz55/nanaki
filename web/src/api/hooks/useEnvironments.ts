import { useQuery } from '@tanstack/react-query';
import { listCatalogEnvironments } from '../generated';
import { queryKeys } from '../queryKeys';

/** The catalog hardly ever changes. */
const staleTime = 5 * 60_000;

/** Fetches the environments in which instances can be created. */
export function useEnvironments() {
  return useQuery({
    queryKey: queryKeys.catalog.environments,
    queryFn: ({ signal }) => listCatalogEnvironments({ signal }),
    staleTime,
  });
}
