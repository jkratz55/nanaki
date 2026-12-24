import type {
  AuditEntry,
  Cluster,
  ClusterToken,
  ConfigKey,
  CostCenter,
  DragonflyLicense,
  Environment,
  GitOpsStatus,
  User,
  Version,
} from '@/api/generated';
import defaultSettings from '@/features/admin/environments/defaultSettings.json';
import { configKeys, platformCostCenter, productionEnvironment, versions } from './catalog';
import { administrator, developer } from './session';

const times = { createdAt: '2026-07-01T08:00:00Z', updatedAt: '2026-07-02T08:00:00Z' };

/** The cluster of `productionEnvironment`, whose Agent does not watch Dragonfly. */
export const productionCluster: Cluster = {
  ...times,
  id: productionEnvironment.cluster.id,
  name: 'aks-prod',
  displayName: 'AKS production',
  description: 'In East US',
  connected: true,
  connectedAt: '2026-07-30T08:00:00Z',
  disconnectedAt: null,
  lastHeartbeatAt: '2026-07-30T12:00:00Z',
  agentVersion: '1.2.3',
  kubernetesVersion: 'v1.34.1',
  capabilities: {
    redisInstanceCrd: true,
    dragonflyCrd: true,
    certManagerCrd: false,
    watchNamespaces: ['redis'],
  },
  instanceCounts: { managed: 3, unmanaged: 1 },
  environment: productionEnvironment,
  warnings: [
    {
      code: 'namespace_not_watched',
      message: 'The Agent does not watch the namespace "dragonfly".',
    },
  ],
};

/** A cluster that is not used yet, whose Agent has never connected. */
export const newCluster: Cluster = {
  ...productionCluster,
  id: '01a2a330-0000-7000-8000-0000000000c2',
  name: 'aks-test',
  displayName: 'AKS test',
  description: '',
  connected: false,
  connectedAt: null,
  lastHeartbeatAt: null,
  agentVersion: null,
  kubernetesVersion: null,
  capabilities: null,
  instanceCounts: { managed: 0, unmanaged: 0 },
  environment: null,
  warnings: [],
};

/** A token that an Agent uses. */
export const agentToken: ClusterToken = {
  id: '01a2a330-0000-7000-8000-000000000301',
  description: 'Agent since July',
  createdBy: { id: administrator.user.id, name: 'Ada Admin', email: 'admin@example.com' },
  createdAt: '2026-07-01T08:00:00Z',
  lastUsedAt: '2026-07-30T08:00:00Z',
  revokedAt: null,
};

const { tls, keyVault, ...settings } = defaultSettings;

/** `productionEnvironment` as administrators see it, with the default settings and TLS. */
export const environment: Environment = {
  ...times,
  id: productionEnvironment.id,
  name: 'prod',
  displayName: 'East US',
  cluster: { id: productionCluster.id, name: 'aks-prod' },
  active: true,
  sortOrder: 10,
  settings: {
    ...settings,
    production: true,
    mergePolicy: 'approval',
    tls: { ...tls, issuerName: 'internal-ca' },
  },
  etag: '"7"',
};

/** What a Key Vault section has if nothing is said. */
export const defaultKeyVault = keyVault;

/** The versions of the catalog as administrators see them. */
export const adminVersions: Version[] = versions.map((version) => ({
  ...version,
  ...times,
  image: `${version.engine}:${version.version}`,
  countsTowardVcpuLimit: false,
}));

/** The cost center of `redisInstance` as administrators see it. */
export const adminCostCenter: CostCenter = { ...platformCostCenter, ...times, active: true };

/** The settings of the catalog as administrators see them. */
export const adminConfigKeys: ConfigKey[] = configKeys.map((configKey, index) => ({
  ...configKey,
  ...times,
  id: `01a2a330-0000-7000-8000-00000000040${index}`,
  status: 'active',
}));

/** The developer, the administrator and somebody who has never signed in. */
export const users: User[] = [
  { ...developer.user, pending: false, lastLoginAt: '2026-07-30T08:00:00Z', teamCount: 1 },
  { ...administrator.user, pending: false, lastLoginAt: '2026-07-30T08:00:00Z', teamCount: 0 },
  {
    id: '01a2a330-0000-7000-8000-000000000003',
    email: 'nadia@example.com',
    name: '',
    isAdmin: false,
    pending: true,
    lastLoginAt: null,
    teamCount: 1,
  },
];

/** The developer has restarted `redisInstance`. */
export const auditEntry: AuditEntry = {
  id: '01a2a330-0000-7000-8000-000000000501',
  at: '2026-07-30T12:00:00Z',
  actor: { id: developer.user.id, email: 'dev@example.com' },
  action: 'operation.restart',
  targetType: 'instance',
  targetId: '01a2a330-0000-7000-8000-000000000101',
  targetName: 'orders-cache',
  instanceId: '01a2a330-0000-7000-8000-000000000101',
  teamId: '01a2a330-0000-7000-8000-0000000000aa',
  clusterId: null,
  outcome: 'success',
  details: { scope: 'all' },
  requestId: 'req-7',
  sourceIp: '10.0.0.7',
};

/** The Portal is up to date, and one file is not in order. */
export const gitOpsStatus: GitOpsStatus = {
  provider: 'bitbucket-datacenter',
  repository: 'PLAT/fleet',
  branch: '',
  head: '4f1d0c9a2b7e',
  indexedCommit: '4f1d0c9a2b7e',
  indexedAt: '2026-07-30T12:00:00Z',
  lastError: null,
  lastSuccessfulPushAt: null,
  webhookEnabled: true,
  lastWebhookAt: '2026-07-30T11:00:00Z',
  lastVetoReason: null,
  lastVetoAt: null,
  warnings: [
    {
      id: '01a2a330-0000-7000-8000-000000000601',
      path: 'clusters/aks-prod/redis/broken.yaml',
      commit: '4f1d0c9a2b7e',
      message: 'is not valid YAML',
      createdAt: '2026-07-30T12:00:00Z',
    },
  ],
};

/** Some of the vCPUs are used, and a change needs more. */
export const license: DragonflyLicense = {
  limit: 100,
  used: 24,
  reserved: 8,
  enforced: true,
  instances: [
    {
      id: '01a2a330-0000-7000-8000-000000000102',
      name: 'sessions',
      cluster: 'aks-prod',
      version: '2.1.0',
      vcpus: 24,
      managed: false,
    },
  ],
};
