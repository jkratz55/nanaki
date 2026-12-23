import { z } from 'zod';
import type { CatalogEnvironment } from '@/api/generated';
import { engineNames } from '@/components/engineNames';
import { isCron } from '@/lib/cron';
import { formatMemory } from '@/lib/format';
import { checkConfigValue } from './configRules';
import {
  configKeysOf,
  limitsOf,
  memoryRange,
  shardMemoryMb,
  type FormCatalog,
} from './formCatalog';
import type { InstanceValues } from './instanceValues';

const namePattern = /^[a-z][a-z\d-]{1,38}[a-z\d]$/;
const maxReasonLength = 500;
const mibPerGib = 1024;
const snapshotPerMemory = 1.2;
const tieringMbPerShard = 256;

/** Reports a problem with a field. */
type Report = (field: string, message: string) => void;

const shape = z.object({
  engine: z.enum(['redis', 'dragonfly']),
  name: z.string(),
  environmentId: z.string(),
  teamId: z.string(),
  costCenterId: z.string(),
  version: z.string(),
  memoryMb: z.number().nullable(),
  replicas: z.number(),
  tls: z.boolean(),
  config: z.array(z.object({ key: z.string(), value: z.string() })),
  reason: z.string().max(maxReasonLength, `Must be at most ${maxReasonLength} characters long`),
  shards: z.number().nullable(),
  hasSnapshots: z.boolean(),
  snapshotCron: z.string(),
  snapshotStorageGb: z.number().nullable(),
  hasTiering: z.boolean(),
  tieringStorageGb: z.number().nullable(),
}) satisfies z.ZodType<InstanceValues>;

/**
 * Builds the rules for the forms, which mirror the most common ones of the Portal (SPEC §6.5),
 * so that most mistakes are pointed out at once. The Portal has the last word.
 *
 * @param before What an existing instance is like. Limits do not apply to what stays the same.
 */
export function instanceSchema(catalog: FormCatalog, before?: InstanceValues) {
  return shape.superRefine((values, context) => {
    const report: Report = (field, message) => {
      context.addIssue({ code: 'custom', path: field.split('.'), message });
    };
    const isNew = (field: keyof InstanceValues) =>
      before === undefined || before[field] !== values[field];
    const environment = catalog.environments.find(({ id }) => id === values.environmentId);

    if (before === undefined) {
      checkBasics(values, environment, report);
    }
    if (isNew('teamId') && values.teamId === '') {
      report('teamId', 'Choose a team');
    }
    if (isNew('costCenterId') && values.costCenterId === '') {
      report('costCenterId', 'Choose a cost center');
    }
    if (values.version === '') {
      report('version', 'Choose a version');
    }
    if (values.memoryMb === null) {
      report('memoryMb', 'Enter the memory');
    } else if (isNew('memoryMb')) {
      checkMemory(values.memoryMb, limitsOf(environment, values.engine), report);
    }
    if (values.engine === 'dragonfly') {
      checkShards(values, environment, isNew('shards'), isNew('memoryMb'), report);
      checkVolumes(values, environment, before === undefined, report);
    }
    checkConfig(values, catalog, before, report);
  });
}

function checkBasics(
  { name, engine }: InstanceValues,
  environment: CatalogEnvironment | undefined,
  report: Report,
): void {
  if (!namePattern.test(name)) {
    report('name', name === '' ? 'Enter a name' : nameRules);
  }
  if (environment === undefined) {
    report('environmentId', 'Choose an environment');
  } else if (!environment[engine].enabled) {
    report('environmentId', `${engineNames[engine]} is not available in this environment`);
  }
}

/** What a name has to look like. */
export const nameRules =
  '3 to 40 lowercase letters, digits and hyphens, beginning with a letter and not ending with a hyphen';

function checkMemory(memoryMb: number, limits: ReturnType<typeof limitsOf>, report: Report): void {
  if (limits === undefined) {
    return;
  }
  const { min, max } = memoryRange(limits);
  if (memoryMb < min || memoryMb > max) {
    report('memoryMb', `Must be between ${formatMemory(min)} and ${formatMemory(max)}`);
  } else if (memoryMb % limits.memoryStepMb !== 0) {
    report('memoryMb', `Must be a multiple of ${limits.memoryStepMb} MiB`);
  }
}

function checkShards(
  { shards, memoryMb }: InstanceValues,
  environment: CatalogEnvironment | undefined,
  hasNewShards: boolean,
  hasNewMemory: boolean,
  report: Report,
): void {
  if (shards === null) {
    report('shards', 'Enter the number of shards');
    return;
  }
  if (environment === undefined) {
    return;
  }
  const { maxShards } = environment.dragonfly;
  if (hasNewShards && (!Number.isInteger(shards) || shards < 1 || shards > maxShards)) {
    report('shards', `Must be a whole number between 1 and ${maxShards}`);
    return;
  }
  const needed = shardMemoryMb(environment, shards);
  if ((hasNewShards || hasNewMemory) && memoryMb !== null && memoryMb < needed) {
    const count = shards === 1 ? '1 shard' : `${shards} shards`;
    report('memoryMb', `Must be at least ${formatMemory(needed)} for ${count}`);
  }
}

function checkVolumes(
  values: InstanceValues,
  environment: CatalogEnvironment | undefined,
  isCreation: boolean,
  report: Report,
): void {
  const { hasSnapshots, snapshotCron, snapshotStorageGb, hasTiering, tieringStorageGb } = values;
  if (hasSnapshots && snapshotCron.trim() !== '' && !isCron(snapshotCron)) {
    report('snapshotCron', 'Must be five fields, such as 0 */6 * * *');
  }
  if (!isCreation) {
    return; // The volumes stay as they are.
  }
  if (hasSnapshots && snapshotStorageGb !== null) {
    const needed = Math.ceil(((values.memoryMb ?? 0) * snapshotPerMemory) / mibPerGib);
    checkSize('snapshotStorageGb', snapshotStorageGb, Math.max(1, needed), Infinity, report);
  }
  if (hasTiering && tieringStorageGb !== null) {
    const needed = Math.ceil(((values.shards ?? 1) * tieringMbPerShard) / mibPerGib);
    const max = environment?.dragonfly.maxTieringStorageGb ?? Infinity;
    checkSize('tieringStorageGb', tieringStorageGb, Math.max(1, needed), max, report);
  }
}

function checkSize(field: string, gib: number, min: number, max: number, report: Report): void {
  if (!Number.isInteger(gib)) {
    report(field, 'Must be a whole number');
  } else if (gib < min) {
    report(field, `Must be at least ${min} GiB`);
  } else if (gib > max) {
    report(field, `Must be at most ${max} GiB`);
  }
}

function checkConfig(
  { engine, config }: InstanceValues,
  catalog: FormCatalog,
  before: InstanceValues | undefined,
  report: Report,
): void {
  const known = configKeysOf(catalog, engine);
  for (const [index, { key, value }] of config.entries()) {
    const isOld = before?.config.some((entry) => entry.key === key && entry.value === value);
    const entry = known.get(key);
    const problem = entry === undefined ? null : checkConfigValue(entry, value);
    if (isOld !== true && problem !== null) {
      report(`config.${index}.value`, problem);
    }
  }
}
