import { QueryClient } from '@tanstack/react-query';
import { ApiError } from '@/api/ApiError';

/** Creates the cache of everything that comes from the Portal. */
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // See below. That the Portal cannot be reached is better than waiting without a word.
        networkMode: 'always',
        staleTime: 30_000,
        gcTime: 5 * 60_000,
        retry: (failures, error) => failures < 1 && error instanceof ApiError && error.isTransient,
      },
      // By default, a mutation that is started while the browser is offline waits, and is carried
      // out whenever the connection returns. Nobody may still want that then, least of all if it
      // deletes something.
      mutations: { retry: false, networkMode: 'always' },
    },
  });
}
