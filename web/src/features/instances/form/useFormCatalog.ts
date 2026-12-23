import { useQueries, type UseQueryResult } from '@tanstack/react-query';
import { catalogQueries } from '@/api/catalogQueries';
import type {
  CatalogConfigKey,
  CatalogEnvironment,
  CatalogVersion,
  CostCenterRef,
  Team,
} from '@/api/generated';
import { teamsQuery } from '@/api/hooks/useTeams';
import type { Loadable } from '@/components/QueryBoundary';
import type { FormCatalog } from './formCatalog';

type List<T> = UseQueryResult<{ items: T[] }>;
type Results = [
  List<CatalogEnvironment>,
  List<Team>,
  List<CostCenterRef>,
  List<CatalogVersion>,
  List<CatalogConfigKey>,
];

/** Fetches everything that the user can choose from in the forms. */
export function useFormCatalog(): Loadable<FormCatalog> {
  const { environments, costCenters, versions, configKeys } = catalogQueries;
  return useQueries({
    queries: [environments, teamsQuery, costCenters, versions, configKeys],
    combine: toCatalog,
  });
}

// Outside the hook, because the result stays the same object only if the function does.
function toCatalog(results: Results): Loadable<FormCatalog> {
  const [environments, teams, costCenters, versions, configKeys] = results;
  const isLoaded =
    environments.data && teams.data && costCenters.data && versions.data && configKeys.data;
  return {
    data: isLoaded && {
      environments: environments.data.items,
      teams: teams.data.items.filter(({ active }) => active),
      costCenters: costCenters.data.items,
      versions: versions.data.items,
      configKeys: configKeys.data.items,
    },
    error: results.find(({ error }) => error !== null)?.error ?? null,
    refetch: () => Promise.all(results.map((result) => result.refetch())),
  };
}
