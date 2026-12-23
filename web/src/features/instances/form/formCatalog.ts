import type {
  CatalogConfigKey,
  CatalogEnvironment,
  CatalogVersion,
  CostCenterRef,
  Engine,
  EngineLimits,
  Team,
} from '@/api/generated';

/** What the user can choose from. */
export interface FormCatalog {
  environments: readonly CatalogEnvironment[];
  teams: readonly Team[];
  costCenters: readonly CostCenterRef[];
  versions: readonly CatalogVersion[];
  configKeys: readonly CatalogConfigKey[];
}

/** Returns the limits of an environment for an engine. */
export function limitsOf(
  environment: CatalogEnvironment | undefined,
  engine: Engine,
): EngineLimits | undefined {
  return environment?.[engine];
}

/** Returns the versions that new instances can have, the default first. */
export function activeVersions(catalog: FormCatalog, engine: Engine): CatalogVersion[] {
  return catalog.versions
    .filter((version) => version.engine === engine && version.status === 'active')
    .sort((a, b) => Number(b.isDefault) - Number(a.isDefault));
}

/** Returns the settings that can be made, by name. */
export function configKeysOf(catalog: FormCatalog, engine: Engine): Map<string, CatalogConfigKey> {
  return new Map(
    catalog.configKeys
      .filter((entry) => entry.engine === engine)
      .map((entry) => [entry.key, entry]),
  );
}

/**
 * Returns the smallest and the largest amount of memory that is a multiple of the step. The
 * limits themselves need not be.
 */
export function memoryRange({ minMemoryMb, maxMemoryMb, memoryStepMb }: EngineLimits): {
  min: number;
  max: number;
} {
  return {
    min: Math.ceil(minMemoryMb / memoryStepMb) * memoryStepMb,
    max: Math.floor(maxMemoryMb / memoryStepMb) * memoryStepMb,
  };
}

/**
 * Returns the usual amounts of memory within the limits: powers of two and the middle between
 * them. The smallest and the largest possible amount are always among them.
 */
export function usualMemorySizes(limits: EngineLimits): number[] {
  const { min, max } = memoryRange(limits);
  const sizes = [min];
  for (let power = 1; power < max; power *= 2) {
    for (const size of [power, power * 1.5]) {
      if (size > min && size < max && size % limits.memoryStepMb === 0) {
        sizes.push(size);
      }
    }
  }
  return max > min ? [...sizes, max] : sizes;
}

/** What Dragonfly needs for each thread, whatever the environment says (SPEC §6.5, rule F3). */
const dragonflyFloorMb = 320;

/** Returns how much memory a Dragonfly instance needs at least. */
export function shardMemoryMb(environment: CatalogEnvironment, shards: number): number {
  return shards * Math.max(dragonflyFloorMb, environment.dragonfly.minMemoryPerShardMb);
}
