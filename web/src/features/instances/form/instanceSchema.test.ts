import { describe, expect, it } from 'vitest';
import {
  configKeys,
  paymentsTeam,
  platformCostCenter,
  productionEnvironment,
  testEnvironment,
  versions,
} from '@/test/fixtures/catalog';
import type { FormCatalog } from './formCatalog';
import { instanceSchema, nameRules } from './instanceSchema';
import type { InstanceValues } from './instanceValues';

const catalog: FormCatalog = {
  environments: [productionEnvironment, testEnvironment],
  teams: [paymentsTeam],
  costCenters: [platformCostCenter],
  versions,
  configKeys,
};

const valid: InstanceValues = {
  engine: 'dragonfly',
  name: 'orders',
  environmentId: productionEnvironment.id,
  teamId: paymentsTeam.id,
  costCenterId: platformCostCenter.id,
  version: '1.40.0',
  memoryMb: 2048,
  replicas: 2,
  tls: false,
  config: [],
  reason: '',
  shards: 2,
  hasSnapshots: true,
  snapshotCron: '',
  snapshotStorageGb: null,
  hasTiering: true,
  tieringStorageGb: null,
};

function problems(changed: Partial<InstanceValues>, before?: InstanceValues) {
  const result = instanceSchema(catalog, before).safeParse({ ...valid, ...changed });
  return Object.fromEntries(
    result.error?.issues.map(({ path, message }) => [path.join('.'), message]) ?? [],
  );
}

describe('instanceSchema', () => {
  it('accepts a complete request', () => {
    expect(problems({})).toEqual({});
  });

  it('says what is missing', () => {
    expect(
      problems({
        name: '',
        environmentId: '',
        teamId: '',
        costCenterId: '',
        version: '',
        memoryMb: null,
        shards: null,
      }),
    ).toEqual({
      name: 'Enter a name',
      environmentId: 'Choose an environment',
      teamId: 'Choose a team',
      costCenterId: 'Choose a cost center',
      version: 'Choose a version',
      memoryMb: 'Enter the memory',
      shards: 'Enter the number of shards',
    });
  });

  it.each(['ab', '1ab', 'a-', 'Orders', 'a_b', 'a'.repeat(41)])('refuses the name %s', (name) => {
    expect(problems({ name })).toEqual({ name: nameRules });
  });

  it.each<[Partial<InstanceValues>, Record<string, string>]>([
    [{ memoryMb: 256 }, { memoryMb: 'Must be at least 1 GiB for 2 shards' }],
    [{ memoryMb: 9216 }, { memoryMb: 'Must be between 512 MiB and 8 GiB' }],
    [{ memoryMb: 2000 }, { memoryMb: 'Must be a multiple of 256 MiB' }],
    [{ shards: 5 }, { memoryMb: 'Must be at least 2.5 GiB for 5 shards' }],
    [{ shards: 0 }, { shards: 'Must be a whole number between 1 and 8' }],
    [{ shards: 9 }, { shards: 'Must be a whole number between 1 and 8' }],
    [{ shards: 1.5 }, { shards: 'Must be a whole number between 1 and 8' }],
    [{ snapshotCron: 'daily' }, { snapshotCron: 'Must be five fields, such as 0 */6 * * *' }],
    [{ snapshotStorageGb: 2 }, { snapshotStorageGb: 'Must be at least 3 GiB' }],
    [{ snapshotStorageGb: 3.5 }, { snapshotStorageGb: 'Must be a whole number' }],
    [{ tieringStorageGb: 0 }, { tieringStorageGb: 'Must be at least 1 GiB' }],
    [{ tieringStorageGb: 11 }, { tieringStorageGb: 'Must be at most 10 GiB' }],
    [{ reason: 'x'.repeat(501) }, { reason: 'Must be at most 500 characters long' }],
    [
      { environmentId: testEnvironment.id, hasTiering: false },
      { environmentId: 'Dragonfly is not available in this environment' },
    ],
  ])('refuses %o', (changed, expected) => {
    expect(problems(changed)).toEqual(expected);
  });

  it('ignores what does not apply', () => {
    const off = { snapshotCron: 'x', snapshotStorageGb: 0.5, tieringStorageGb: 99 };
    expect(problems({ ...off, hasSnapshots: false, hasTiering: false })).toEqual({});
    expect(problems({ ...off, engine: 'redis', version: '8.2.1', shards: null })).toEqual({});
  });

  it('checks the settings of the chosen engine', () => {
    const config = [
      { key: 'maxmemory-policy', value: 'noeviction' },
      { key: 'timeout', value: 'never' },
      { key: 'gone', value: 'x' }, // The Portal decides.
    ];
    expect(problems({ engine: 'redis', config })).toEqual({
      'config.1.value': 'Must be a whole number',
    });
  });

  it('applies limits only to what changes', () => {
    const before: InstanceValues = {
      ...valid,
      engine: 'redis',
      teamId: '',
      memoryMb: 9999,
      config: [{ key: 'timeout', value: '-1' }],
    };
    expect(problems(before, before)).toEqual({});
    expect(problems({ ...before, memoryMb: 9998 }, before)).toEqual({
      memoryMb: 'Must be between 256 MiB and 4 GiB',
    });
    expect(problems({ ...before, config: [{ key: 'timeout', value: '-2' }] }, before)).toEqual({
      'config.0.value': 'Must be at least 0',
    });
  });

  it('applies the limits for shards only if they or the memory change', () => {
    const before = { ...valid, shards: 12, memoryMb: 1024, snapshotStorageGb: 1 };
    expect(problems(before, before)).toEqual({});
    expect(problems({ ...before, memoryMb: 1280 }, before)).toEqual({
      memoryMb: 'Must be at least 6 GiB for 12 shards',
    });
    expect(problems({ ...before, shards: 13 }, before)).toEqual({
      shards: 'Must be a whole number between 1 and 8',
    });
  });
});
