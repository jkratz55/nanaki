import { useQueries } from '@tanstack/react-query';
import { listInstances, type Engine } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

const engines: Engine[] = ['redis', 'dragonfly'];

/**
 * Finds out of which engines an environment has managed instances. Until that is known, it is
 * assumed that there are some.
 *
 * @param environmentId Undefined for an environment that does not exist yet.
 */
export function useEnginesInUse(environmentId: string | undefined): Record<Engine, boolean> {
  const [redis, dragonfly] = useQueries({
    queries: engines.map((engine) => {
      const query = { environmentId: environmentId ?? '', engine, managed: true, pageSize: 1 };
      return {
        queryKey: queryKeys.instances.list(query),
        queryFn: ({ signal }: { signal: AbortSignal }) => listInstances({ query, signal }),
        enabled: environmentId !== undefined,
      };
    }),
    combine: (results) => results.map(({ data }) => data?.total !== 0),
  });
  return environmentId === undefined
    ? { redis: false, dragonfly: false }
    : { redis: redis !== false, dragonfly: dragonfly !== false };
}
