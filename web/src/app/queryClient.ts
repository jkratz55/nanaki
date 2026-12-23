import { QueryClient } from '@tanstack/react-query';
import { ApiError } from '@/api/ApiError';

/** Creates the cache of everything that comes from the Portal. */
export function createQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        gcTime: 5 * 60_000,
        retry: (failures, error) => failures < 1 && error instanceof ApiError && error.isTransient,
      },
      mutations: { retry: false },
    },
  });
}
