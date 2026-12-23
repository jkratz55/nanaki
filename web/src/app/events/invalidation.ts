import type { QueryClient, QueryKey } from '@tanstack/react-query';
import { queryKeys } from '@/api/queryKeys';

const { instances, changes, operations, clusters } = queryKeys;

/** What to fetch again for each type of event, given the ID of what has changed. */
const affected = {
  'instance.updated': (id: string) => [instances.lists, instances.detail(id)],
  // Instances show their open change, and timelines the latest state of each change. The event
  // does not say which instance it is, but hardly ever is there more than one on the screen.
  'change_request.updated': (id: string) => [
    changes.lists,
    changes.detail(id),
    instances.lists,
    instances.details,
    instances.activities,
  ],
  'operation.updated': (id: string) => [
    operations.lists,
    operations.detail(id),
    instances.details,
    instances.activities,
  ],
  // Instances show whether their cluster is connected.
  'cluster.updated': (id: string) => [
    clusters.lists,
    clusters.detail(id),
    instances.lists,
    instances.details,
  ],
} satisfies Record<string, (id: string) => QueryKey[]>;

/** The events that say what has changed. For `resync`, see EventStreamProvider. */
export type UpdateEvent = keyof typeof affected;

/** All types of events that say what has changed. */
export const updateEvents = Object.keys(affected) as UpdateEvent[];

/** Everything that events keep up to date. */
export const liveKeys: readonly QueryKey[] = [
  instances.all,
  changes.all,
  operations.all,
  clusters.all,
];

/** Returns the keys of what an event makes outdated. */
export function keysOf(event: UpdateEvent, id: string): QueryKey[] {
  return affected[event](id);
}

/**
 * Marks what is in the cache as outdated. What is on the screen is fetched again, but only if
 * the user can see it: requests count as a use of the session, so a tab in the background must
 * not send any. It catches up as soon as it is visible again.
 */
export function invalidate(queryClient: QueryClient, keys: readonly QueryKey[]): void {
  const refetchType = document.visibilityState === 'visible' ? 'active' : 'none';
  for (const queryKey of keys) {
    void queryClient.invalidateQueries({ queryKey, refetchType });
  }
}
