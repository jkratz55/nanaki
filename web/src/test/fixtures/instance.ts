import type { CatalogEnvironment, InstanceDetail, InstancePod, Team } from '@/api/generated';

const pod: InstancePod = {
  name: 'orders-cache-0',
  component: 'engine',
  role: 'master',
  ready: true,
  restarts: 0,
  node: 'node-a',
  startedAt: '2026-07-30T14:00:00Z',
  image: 'redis:8.2.1',
  upToDate: true,
  waitingReason: '',
};

/** A Redis instance in production that Nanaki has created. It is fine. */
export const redisInstance: InstanceDetail = {
  id: '01a2a330-0000-7000-8000-000000000101',
  name: 'orders-cache',
  engine: 'redis',
  resourceKind: 'redis_instance',
  managed: true,
  status: 'ready',
  statusMessage: 'All pods are ready',
  environment: {
    id: '01a2a330-0000-7000-8000-0000000000e1',
    name: 'prod',
    displayName: 'East US',
    production: true,
  },
  cluster: {
    id: '01a2a330-0000-7000-8000-0000000000c1',
    name: 'aks-prod',
    connected: true,
    lastHeartbeatAt: '2026-07-30T14:05:00Z',
    disconnectedAt: null,
  },
  namespace: 'redis',
  team: { id: '01a2a330-0000-7000-8000-0000000000aa', slug: 'payments', name: 'Payments' },
  costCenter: {
    id: '01a2a330-0000-7000-8000-0000000000cc',
    code: 'CC-4411',
    name: 'Payments Platform',
  },
  version: '8.2.1',
  memoryMb: 1536,
  replicas: 3,
  readyReplicas: 3,
  tls: true,
  observedAt: '2026-07-30T14:05:00Z',
  stale: false,
  manifestDrift: false,
  openChangeRequest: null,
  createdAt: '2026-07-30T13:55:00Z',
  desiredSpec: null,
  desiredSpecEtag: null,
  gitPath: 'clusters/aks-prod/redis/orders-cache.yaml',
  firstReadyAt: '2026-07-30T14:01:00Z',
  activeOperation: null,
  connection: {
    primary: { host: 'orders-cache.redis.svc', port: 6379 },
    readOnly: { host: 'orders-cache.redis.svc', port: 6380 },
    sentinel: null,
    tls: true,
    caPem: '-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n',
    certificateNotAfter: '2027-07-30T14:00:00Z',
    authEnabled: true,
    keyVault: { configured: true, synced: true, secretName: 'redis-orders-cache', message: '' },
  },
  credentials: {
    passwordVersion: 2,
    rotationPhase: '',
    rotationFinalizeAfter: null,
    lastRotatedAt: '2026-07-30T14:02:00Z',
  },
  pods: [
    pod,
    { ...pod, name: 'orders-cache-1', role: 'replica', node: 'node-b' },
    { ...pod, name: 'orders-cache-haproxy-x', component: 'proxy', role: null },
  ],
  conditions: [
    {
      type: 'RolloutComplete',
      status: 'True',
      reason: 'AllPodsUpdated',
      message: '',
      lastTransitionTime: '2026-07-30T14:01:00Z',
    },
  ],
  rollout: { inProgress: false, stalled: false, step: '', message: '', startedAt: null },
  dragonfly: null,
  storageGb: 4,
  permissions: {
    update: true,
    delete: true,
    operate: true,
    revealCredentials: true,
    rotateCredentials: true,
    assignTeam: false,
  },
  links: { grafana: null, pullRequest: null, gitFile: null },
};

/** A Dragonfly instance that was on its cluster before Nanaki, and belongs to nobody. */
export const dragonflyInstance: InstanceDetail = {
  ...redisInstance,
  id: '01a2a330-0000-7000-8000-000000000102',
  name: 'sessions',
  engine: 'dragonfly',
  resourceKind: 'dragonfly',
  managed: false,
  environment: null,
  team: null,
  costCenter: null,
  version: 'v1.40.0',
  memoryMb: 512,
  firstReadyAt: null,
  gitPath: null,
  connection: {
    primary: { host: 'sessions.dragonfly.svc', port: 6379 },
    readOnly: null,
    sentinel: null,
    tls: false,
    caPem: null,
    certificateNotAfter: null,
    authEnabled: false,
    keyVault: { configured: false, synced: false, secretName: '', message: '' },
  },
  credentials: {
    passwordVersion: 0,
    rotationPhase: '',
    rotationFinalizeAfter: null,
    lastRotatedAt: null,
  },
  conditions: [],
  storageGb: null,
  dragonfly: { shards: 2, snapshotCron: '', snapshotStorageGb: 1, tieringStorageGb: null },
  permissions: {
    ...redisInstance.permissions,
    update: false,
    delete: false,
    revealCredentials: false,
    rotateCredentials: false,
  },
};

/** The environment of `redisInstance`, as far as pages of instances care. */
export const productionEnvironment: Pick<CatalogEnvironment, 'id' | 'name' | 'displayName'> = {
  id: '01a2a330-0000-7000-8000-0000000000e1',
  name: 'prod',
  displayName: 'East US',
};

/** The team of the developer. */
export const paymentsTeam: Team = {
  id: '01a2a330-0000-7000-8000-0000000000aa',
  slug: 'payments',
  name: 'Payments',
  defaultCostCenter: null,
  active: true,
  memberCount: 1,
  instanceCount: 1,
  myRole: 'owner',
};
