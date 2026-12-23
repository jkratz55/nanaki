import type { ListChangeRequestsData } from './generated';

/**
 * The keys of everything in the query cache. What belongs together has the same beginning, so
 * that it can be invalidated together (app/events/invalidation.ts).
 */
export const queryKeys = {
  session: ['session'],
  instances: {
    all: ['instances'],
    lists: ['instances', 'list'],
    detail: (id: string) => ['instances', 'detail', id],
    /** The timelines of all instances. */
    activities: ['instances', 'activity'],
  },
  changes: {
    all: ['changes'],
    lists: ['changes', 'list'],
    list: (filters: ListChangeRequestsData['query']) => ['changes', 'list', filters],
    detail: (id: string) => ['changes', 'detail', id],
  },
  operations: {
    all: ['operations'],
    lists: ['operations', 'list'],
    detail: (id: string) => ['operations', 'detail', id],
  },
  clusters: {
    all: ['clusters'],
    lists: ['clusters', 'list'],
    detail: (id: string) => ['clusters', 'detail', id],
  },
} as const;
