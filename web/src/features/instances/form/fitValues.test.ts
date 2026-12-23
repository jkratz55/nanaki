import { describe, expect, it } from 'vitest';
import {
  configKeys,
  paymentsTeam,
  platformCostCenter,
  productionEnvironment,
  searchCostCenter,
  searchTeam,
  testEnvironment,
  versions,
} from '@/test/fixtures/catalog';
import { defaultCostCenter, fitValues, initialValues } from './fitValues';
import type { FormCatalog } from './formCatalog';

const small: FormCatalog = {
  environments: [productionEnvironment],
  teams: [paymentsTeam],
  costCenters: [platformCostCenter],
  versions,
  configKeys,
};
const big: FormCatalog = {
  ...small,
  environments: [productionEnvironment, testEnvironment],
  teams: [paymentsTeam, searchTeam],
  costCenters: [platformCostCenter, searchCostCenter],
};

describe('initialValues', () => {
  it('chooses what is the only choice', () => {
    expect(initialValues(small, 'redis')).toMatchObject({
      engine: 'redis',
      environmentId: productionEnvironment.id,
      teamId: paymentsTeam.id,
      costCenterId: platformCostCenter.id,
      version: '8.12.0',
      memoryMb: 1024,
      replicas: 3,
      hasSnapshots: true,
    });
  });

  it('leaves the rest to the user', () => {
    expect(initialValues(big, 'dragonfly')).toMatchObject({
      environmentId: '',
      teamId: '',
      costCenterId: '',
      version: '1.40.0',
      replicas: 0,
    });
  });
});

it('knows the usual cost center of a team, if it can be chosen', () => {
  expect(defaultCostCenter(big, searchTeam.id)).toBe(searchCostCenter.id);
  expect(defaultCostCenter({ ...small, teams: [searchTeam] }, searchTeam.id)).toBe('');
  expect(defaultCostCenter(big, '')).toBe('');
});

describe('fitValues', () => {
  const values = {
    ...initialValues(small, 'redis'),
    version: '8.2.1',
    memoryMb: 4096,
    replicas: 5,
    tls: true,
    hasTiering: true,
    shards: 8,
    config: [{ key: 'timeout', value: '300' }],
  };

  it('keeps what is possible', () => {
    expect(fitValues(values, big)).toEqual(values);
  });

  it('changes what the environment does not allow', () => {
    expect(fitValues({ ...values, environmentId: testEnvironment.id }, big)).toEqual({
      ...values,
      environmentId: testEnvironment.id,
      memoryMb: 512,
      replicas: 3,
      tls: false,
      hasTiering: false,
    });
  });

  it('forgets what means nothing to the other engine', () => {
    expect(fitValues({ ...values, engine: 'dragonfly', memoryMb: 256, shards: 12 }, big)).toEqual({
      ...values,
      engine: 'dragonfly',
      version: '1.40.0',
      memoryMb: 512,
      replicas: 2,
      shards: 8,
      config: [],
    });
  });

  it('leaves empty fields empty', () => {
    expect(fitValues({ ...values, memoryMb: null, shards: null }, big)).toMatchObject({
      memoryMb: null,
      shards: null,
    });
  });
});
