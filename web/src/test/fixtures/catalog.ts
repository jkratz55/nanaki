import type {
  CatalogConfigKey,
  CatalogEnvironment,
  CatalogVersion,
  CostCenterRef,
  DerivedSpec,
  Team,
} from '@/api/generated';

/** The environment of `redisInstance`: production, in which changes need approval. */
export const productionEnvironment: CatalogEnvironment = {
  id: '01a2a330-0000-7000-8000-0000000000e1',
  name: 'prod',
  displayName: 'East US',
  production: true,
  mergePolicy: 'approval',
  cluster: { id: '01a2a330-0000-7000-8000-0000000000c1', name: 'aks-prod', connected: true },
  tlsAvailable: true,
  keyVaultEnabled: true,
  redis: {
    enabled: true,
    namespace: 'redis',
    minMemoryMb: 256,
    maxMemoryMb: 4096,
    memoryStepMb: 256,
    allowedReplicas: [3, 5],
    defaultReplicas: 3,
  },
  dragonfly: {
    enabled: true,
    namespace: 'dragonfly',
    minMemoryMb: 512,
    maxMemoryMb: 8192,
    memoryStepMb: 256,
    allowedReplicas: [1, 2, 3],
    defaultReplicas: 2,
    maxShards: 8,
    minMemoryPerShardMb: 512,
    tieringEnabled: true,
    maxTieringStorageGb: 10,
  },
};

/** A small environment without Dragonfly, TLS and approvals. */
export const testEnvironment: CatalogEnvironment = {
  ...productionEnvironment,
  id: '01a2a330-0000-7000-8000-0000000000e2',
  name: 'test',
  displayName: 'Test',
  production: false,
  mergePolicy: 'auto',
  tlsAvailable: false,
  redis: { ...productionEnvironment.redis, maxMemoryMb: 512, allowedReplicas: [3] },
  dragonfly: { ...productionEnvironment.dragonfly, enabled: false, tieringEnabled: false },
};

/** The cost center of `redisInstance`. */
export const platformCostCenter: CostCenterRef = {
  id: '01a2a330-0000-7000-8000-0000000000cc',
  code: 'CC-4411',
  name: 'Payments Platform',
};

/** Another cost center. */
export const searchCostCenter: CostCenterRef = {
  id: '01a2a330-0000-7000-8000-0000000000cd',
  code: 'CC-5500',
  name: 'Search',
};

/** The team of the developer. */
export const paymentsTeam: Team = {
  id: '01a2a330-0000-7000-8000-0000000000aa',
  slug: 'payments',
  name: 'Payments',
  defaultCostCenter: platformCostCenter,
  active: true,
  memberCount: 1,
  instanceCount: 1,
  myRole: 'owner',
};

/** Another team, with a cost center of its own. */
export const searchTeam: Team = {
  ...paymentsTeam,
  id: '01a2a330-0000-7000-8000-0000000000ab',
  slug: 'search',
  name: 'Search',
  defaultCostCenter: searchCostCenter,
};

const version: CatalogVersion = {
  id: '01a2a330-0000-7000-8000-0000000000b1',
  engine: 'redis',
  version: '8.2.1',
  status: 'active',
  isDefault: false,
  notes: '',
  licenseNote: 'AGPLv3',
};

/** Three versions of Redis, of which one is deprecated, and one of Dragonfly. */
export const versions: CatalogVersion[] = [
  {
    ...version,
    id: '01a2a330-0000-7000-8000-0000000000b0',
    version: '8.0.3',
    status: 'deprecated',
  },
  version,
  {
    ...version,
    id: '01a2a330-0000-7000-8000-0000000000b2',
    version: '8.12.0',
    isDefault: true,
    licenseNote: 'RSALv2',
  },
  {
    ...version,
    id: '01a2a330-0000-7000-8000-0000000000b3',
    engine: 'dragonfly',
    version: '1.40.0',
    isDefault: true,
    licenseNote: 'BSL 1.1',
  },
];

const key: CatalogConfigKey = {
  engine: 'redis',
  key: 'timeout',
  valueType: 'int',
  enumValues: [],
  min: 0,
  max: 86400,
  pattern: null,
  description: 'Closes idle connections after so many seconds',
};

/** One setting of each type. */
export const configKeys: CatalogConfigKey[] = [
  key,
  {
    ...key,
    key: 'maxmemory-policy',
    valueType: 'enum',
    enumValues: ['noeviction', 'allkeys-lru'],
    min: null,
    max: null,
    description: 'What to remove when the memory is full',
  },
  {
    ...key,
    key: 'notify-keyspace-events',
    valueType: 'string',
    min: null,
    max: null,
    pattern: '^[KEg$]{0,16}$',
    description: 'Which events clients can subscribe to',
  },
  {
    ...key,
    engine: 'dragonfly',
    key: 'cache_mode',
    valueType: 'bool',
    min: null,
    max: null,
    description: 'Evicts instead of refusing writes',
  },
];

/** What the Portal makes of a request for a Redis instance. */
export const derivedRedis: DerivedSpec = {
  cpuMillis: 500,
  memoryMb: 1024,
  maxMemoryMb: 768,
  storageGbPerPod: 2,
  tieringStorageGbPerPod: null,
  totalPods: 5,
  proxyPods: 2,
  vcpus: 0,
  mergePolicy: 'approval',
  namespace: 'redis',
  keyVaultSecretName: 'redis-orders-cache',
  endpoints: {
    primary: 'orders-haproxy.redis.svc.cluster.local:6379',
    readOnly: 'orders-haproxy.redis.svc.cluster.local:6380',
  },
  changes: [],
};

/** The choices of a developer with one team, in one environment. */
export const catalogForTest = {
  environments: [productionEnvironment],
  teams: [paymentsTeam],
  costCenters: [platformCostCenter, searchCostCenter],
  versions,
  configKeys,
};
