import { queryOptions } from '@tanstack/react-query';
import {
  listCatalogConfigKeys,
  listCatalogCostCenters,
  listCatalogEnvironments,
  listCatalogVersions,
} from './generated';
import { queryKeys } from './queryKeys';

/** The catalog hardly ever changes. */
const staleTime = 5 * 60_000;

/** The queries for what administrators have made available. */
export const catalogQueries = {
  environments: queryOptions({
    queryKey: queryKeys.catalog.environments,
    queryFn: ({ signal }) => listCatalogEnvironments({ signal }),
    staleTime,
  }),
  versions: queryOptions({
    queryKey: queryKeys.catalog.versions,
    queryFn: ({ signal }) => listCatalogVersions({ signal }),
    staleTime,
  }),
  costCenters: queryOptions({
    queryKey: queryKeys.catalog.costCenters,
    queryFn: ({ signal }) => listCatalogCostCenters({ signal }),
    staleTime,
  }),
  configKeys: queryOptions({
    queryKey: queryKeys.catalog.configKeys,
    queryFn: ({ signal }) => listCatalogConfigKeys({ signal }),
    staleTime,
  }),
};
