import type {
  GetInstanceMetricsData,
  ListAuditEntriesData,
  ListChangeRequestsData,
  ListClustersData,
  ListClusterTokensData,
  ListConfigKeysData,
  ListCostCentersData,
  ListEnvironmentsData,
  ListInstanceOperationsData,
  ListInstancesData,
  ListUsersData,
  ListVersionsData,
} from './generated';

/**
 * The keys of everything in the query cache. What belongs together has the same beginning, so
 * that it can be invalidated together (app/events/invalidation.ts).
 */
export const queryKeys = {
  session: ['session'],
  capabilities: ['capabilities'],
  instances: {
    all: ['instances'],
    lists: ['instances', 'list'],
    list: (query: ListInstancesData['query']) => ['instances', 'list', query],
    details: ['instances', 'detail'],
    detail: (id: string) => ['instances', 'detail', id],
    /** The timelines of all instances. */
    activities: ['instances', 'activity'],
    activity: (id: string, page: number) => ['instances', 'activity', id, page],
  },
  /** Not below `instances`: no event tells about new measurements. */
  metrics: (instanceId: string, query: GetInstanceMetricsData['query']) => [
    'metrics',
    instanceId,
    query,
  ],
  /** What the Portal would say to a request. The key is the request itself. */
  validations: (request: unknown) => ['validations', request],
  catalog: {
    all: ['catalog'],
    environments: ['catalog', 'environments'],
    versions: ['catalog', 'versions'],
    costCenters: ['catalog', 'cost-centers'],
    configKeys: ['catalog', 'config-keys'],
  },
  teams: {
    all: ['teams'],
    list: ['teams', 'list'],
    detail: (id: string) => ['teams', 'detail', id],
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
    list: (instanceId: string, query: ListInstanceOperationsData['query']) => [
      'operations',
      'list',
      instanceId,
      query,
    ],
    detail: (id: string) => ['operations', 'detail', id],
  },
  clusters: {
    all: ['clusters'],
    lists: ['clusters', 'list'],
    list: (query: ListClustersData['query']) => ['clusters', 'list', query],
    detail: (id: string) => ['clusters', 'detail', id],
    /** All pages of the tokens of a cluster. */
    tokens: (id: string) => ['clusters', 'tokens', id],
    tokenPage: (id: string, query: ListClusterTokensData['query']) => [
      'clusters',
      'tokens',
      id,
      query,
    ],
  },
  /** What only administrators see. For what everybody can choose from, see `catalog`. */
  admin: {
    environments: {
      all: ['admin', 'environments'],
      list: (query: ListEnvironmentsData['query']) => ['admin', 'environments', 'list', query],
      detail: (id: string) => ['admin', 'environments', 'detail', id],
    },
    versions: {
      all: ['admin', 'versions'],
      list: (query: ListVersionsData['query']) => ['admin', 'versions', query],
    },
    costCenters: {
      all: ['admin', 'cost-centers'],
      list: (query: ListCostCentersData['query']) => ['admin', 'cost-centers', query],
    },
    configKeys: {
      all: ['admin', 'config-keys'],
      list: (query: ListConfigKeysData['query']) => ['admin', 'config-keys', query],
    },
    users: {
      all: ['admin', 'users'],
      list: (query: ListUsersData['query']) => ['admin', 'users', query],
    },
    audit: (query: ListAuditEntriesData['query']) => ['admin', 'audit', query],
    fleetRepo: ['admin', 'fleet-repo'],
    license: ['admin', 'license'],
  },
} as const;
