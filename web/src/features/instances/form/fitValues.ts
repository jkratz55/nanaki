import type { Engine } from '@/api/generated';
import {
  activeVersions,
  configKeysOf,
  limitsOf,
  memoryRange,
  type FormCatalog,
} from './formCatalog';
import type { InstanceValues } from './instanceValues';

const usualMemoryMb = 1024;

/** Returns what the form for a new instance contains at first. What is the only choice is made. */
export function initialValues(catalog: FormCatalog, engine: Engine): InstanceValues {
  const [environment, ...otherEnvironments] = catalog.environments;
  const [team, ...otherTeams] = catalog.teams;
  const teamId = otherTeams.length === 0 ? (team?.id ?? '') : '';
  return fitValues(
    {
      engine,
      name: '',
      environmentId: otherEnvironments.length === 0 ? (environment?.id ?? '') : '',
      teamId,
      costCenterId: defaultCostCenter(catalog, teamId),
      version: '',
      memoryMb: usualMemoryMb,
      replicas: 0,
      tls: false,
      config: [],
      reason: '',
      shards: 1,
      hasSnapshots: true,
      snapshotCron: '',
      snapshotStorageGb: null,
      hasTiering: false,
      tieringStorageGb: null,
    },
    catalog,
  );
}

/** Returns the cost center that a team usually has, or '' if there is none that can be chosen. */
export function defaultCostCenter(catalog: FormCatalog, teamId: string): string {
  const id = catalog.teams.find((team) => team.id === teamId)?.defaultCostCenter?.id;
  return catalog.costCenters.some((costCenter) => costCenter.id === id) ? (id ?? '') : '';
}

/**
 * Changes what is not possible with the chosen engine and environment. What the user has
 * chosen stays if it can.
 */
export function fitValues(values: InstanceValues, catalog: FormCatalog): InstanceValues {
  const { engine } = values;
  const versions = activeVersions(catalog, engine).map(({ version }) => version);
  const keys = configKeysOf(catalog, engine);
  const fitting = {
    ...values,
    version: versions.includes(values.version) ? values.version : (versions[0] ?? ''),
    config: values.config.filter(({ key }) => keys.has(key)),
  };
  const environment = catalog.environments.find(({ id }) => id === values.environmentId);
  const limits = limitsOf(environment, engine);
  if (environment === undefined || limits === undefined) {
    return fitting;
  }
  const { min, max } = memoryRange(limits);
  const { maxShards, tieringEnabled } = environment.dragonfly;
  return {
    ...fitting,
    memoryMb: values.memoryMb && Math.min(Math.max(values.memoryMb, min), max),
    replicas: limits.allowedReplicas.includes(values.replicas)
      ? values.replicas
      : limits.defaultReplicas,
    tls: values.tls && environment.tlsAvailable,
    shards: values.shards && Math.min(values.shards, maxShards),
    hasTiering: values.hasTiering && tieringEnabled,
  };
}
