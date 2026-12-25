import type {
  CreateInstanceRequest,
  Engine,
  InstanceDetail,
  UpdateInstanceRequest,
} from '@/api/generated';

/** A setting of the engine. */
export interface ConfigEntry {
  key: string;
  value: string;
}

/** What the forms for new and for existing instances contain. Numbers are null while empty. */
export interface InstanceValues {
  engine: Engine;
  name: string;
  environmentId: string;
  teamId: string;
  costCenterId: string;
  version: string;
  memoryMb: number | null;
  replicas: number;
  tls: boolean;
  config: ConfigEntry[];
  reason: string;
  // The rest is for Dragonfly only, and ignored for Redis.
  shards: number | null;
  hasSnapshots: boolean;
  /** Empty to save only when a pod stops. */
  snapshotCron: string;
  /** Null for the size that the Portal recommends. */
  snapshotStorageGb: number | null;
  hasTiering: boolean;
  /** Null for the recommended size. */
  tieringStorageGb: number | null;
}

/** What people confirm only if the change has such a consequence. */
export interface Acknowledgements {
  tlsChange: boolean;
  overwrite: boolean;
  dataLoss: boolean;
}

const mibPerGib = 1024;
const tieringPerMemory = 4;

/** Returns the size of the tiering volume if the user does not care. */
export function defaultTieringStorageGb(memoryMb: number, maxStorageGb: number): number {
  return Math.min(Math.max(1, Math.ceil((memoryMb * tieringPerMemory) / mibPerGib)), maxStorageGb);
}

/**
 * Returns the request for a new instance, or null as long as the Portal could make no sense of
 * it. It need not be valid otherwise.
 *
 * @param maxTieringStorageGb The limit of the environment.
 */
export function toCreateRequest(
  values: InstanceValues,
  maxTieringStorageGb: number,
): CreateInstanceRequest | null {
  const { engine, environmentId, teamId, costCenterId, version, memoryMb, shards } = values;
  if (environmentId === '' || teamId === '' || costCenterId === '' || memoryMb === null) {
    return null;
  }
  const reason = values.reason.trim();
  const request: CreateInstanceRequest = {
    engine,
    name: values.name,
    environmentId,
    teamId,
    costCenterId,
    version,
    memoryMb,
    replicas: values.replicas,
    tls: values.tls,
    config: toSettings(values.config),
    ...(reason !== '' && { reason }),
  };
  if (engine === 'redis') {
    return request;
  }
  if (shards === null) {
    return null;
  }
  const { hasSnapshots, snapshotCron, snapshotStorageGb, hasTiering, tieringStorageGb } = values;
  request.dragonfly = {
    shards,
    ...(hasSnapshots && {
      snapshot: {
        cron: snapshotCron.trim(),
        ...(snapshotStorageGb !== null && { storageGb: snapshotStorageGb }),
      },
    }),
    ...(hasTiering && {
      tieringStorageGb: tieringStorageGb ?? defaultTieringStorageGb(memoryMb, maxTieringStorageGb),
    }),
  };
  return request;
}

/** Returns what the form contains before the user changes the instance, or null if it is not managed. */
export function valuesOf(instance: InstanceDetail): InstanceValues | null {
  const { desiredSpec: spec, environment, team, costCenter } = instance;
  if (spec === null) {
    return null;
  }
  return {
    engine: spec.engine,
    name: spec.name,
    environmentId: environment?.id ?? '',
    teamId: team?.id ?? '',
    costCenterId: costCenter?.id ?? '',
    version: spec.version,
    memoryMb: spec.memoryMb,
    replicas: spec.replicas,
    tls: spec.tls,
    config: Object.entries(spec.config ?? {}).map(([key, value]) => ({ key, value })),
    reason: '',
    shards: spec.dragonfly?.shards ?? null,
    hasSnapshots: spec.dragonfly?.snapshot !== undefined,
    snapshotCron: spec.dragonfly?.snapshot?.cron ?? '',
    snapshotStorageGb: spec.dragonfly?.snapshot?.storageGb ?? null,
    hasTiering: spec.dragonfly?.tiering !== undefined,
    tieringStorageGb: spec.dragonfly?.tiering?.storageGb ?? null,
  };
}

/**
 * Returns the request that changes only what the user has changed, so that nobody else's
 * change is undone, or null as long as something is missing.
 */
export function toUpdateRequest(
  before: InstanceValues,
  after: InstanceValues,
): UpdateInstanceRequest | null {
  if (after.memoryMb === null || (after.engine === 'dragonfly' && after.shards === null)) {
    return null;
  }
  const dragonfly = {
    ...(after.shards !== null && after.shards !== before.shards && { shards: after.shards }),
    ...(after.snapshotCron.trim() !== before.snapshotCron && {
      snapshotCron: after.snapshotCron.trim(),
    }),
  };
  const config = toSettings(after.config);
  return {
    ...(after.version !== before.version && { version: after.version }),
    ...(after.memoryMb !== before.memoryMb && { memoryMb: after.memoryMb }),
    ...(after.replicas !== before.replicas && { replicas: after.replicas }),
    ...(after.tls !== before.tls && { tls: after.tls }),
    ...(!isSame(config, toSettings(before.config)) && { config }),
    ...(after.teamId !== before.teamId && { teamId: after.teamId }),
    ...(after.costCenterId !== before.costCenterId && { costCenterId: after.costCenterId }),
    ...(Object.keys(dragonfly).length > 0 && { dragonfly }),
  };
}

function toSettings(entries: readonly ConfigEntry[]): Record<string, string> {
  return Object.fromEntries(entries.map(({ key, value }) => [key, value]));
}

function isSame(a: Record<string, string>, b: Record<string, string>): boolean {
  const keys = Object.keys(a);
  return keys.length === Object.keys(b).length && keys.every((key) => a[key] === b[key]);
}
