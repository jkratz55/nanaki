import { describe, expect, it } from 'vitest';
import type { InstanceDetail } from '@/api/generated';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import {
  defaultTieringStorageGb,
  toCreateRequest,
  toUpdateRequest,
  valuesOf,
  type InstanceValues,
} from './instanceValues';

const redis: InstanceValues = {
  engine: 'redis',
  name: 'orders',
  environmentId: 'e1',
  teamId: 't1',
  costCenterId: 'c1',
  version: '8.2.1',
  memoryMb: 1024,
  replicas: 3,
  tls: true,
  config: [{ key: 'timeout', value: '300' }],
  reason: '  ',
  shards: 2,
  hasSnapshots: true,
  snapshotCron: ' 0 3 * * * ',
  snapshotStorageGb: null,
  hasTiering: true,
  tieringStorageGb: null,
};
const dragonfly: InstanceValues = { ...redis, engine: 'dragonfly', config: [] };

describe('toCreateRequest', () => {
  it('leaves out what is for Dragonfly only', () => {
    expect(toCreateRequest(redis, 100)).toEqual({
      engine: 'redis',
      name: 'orders',
      environmentId: 'e1',
      teamId: 't1',
      costCenterId: 'c1',
      version: '8.2.1',
      memoryMb: 1024,
      replicas: 3,
      tls: true,
      config: { timeout: '300' },
    });
  });

  it('leaves the size of the snapshot volume to the Portal', () => {
    expect(toCreateRequest({ ...dragonfly, reason: ' Launch ' }, 100)).toMatchObject({
      reason: 'Launch',
      dragonfly: { shards: 2, snapshot: { cron: '0 3 * * *' }, tieringStorageGb: 4 },
    });
  });

  it('contains what the user has chosen', () => {
    const chosen = { ...dragonfly, snapshotStorageGb: 9, tieringStorageGb: 7 };
    expect(toCreateRequest(chosen, 100)?.dragonfly).toEqual({
      shards: 2,
      snapshot: { cron: '0 3 * * *', storageGb: 9 },
      tieringStorageGb: 7,
    });
    const none = { ...chosen, hasSnapshots: false, hasTiering: false };
    expect(toCreateRequest(none, 100)?.dragonfly).toEqual({ shards: 2 });
  });

  it.each<Partial<InstanceValues>>([
    { environmentId: '' },
    { teamId: '' },
    { costCenterId: '' },
    { memoryMb: null },
    { shards: null },
  ])('needs more than %o', (missing) => {
    expect(toCreateRequest({ ...dragonfly, ...missing }, 100)).toBeNull();
  });
});

it('recommends four times the memory for tiering, within the limit', () => {
  expect(defaultTieringStorageGb(1025, 100)).toBe(5);
  expect(defaultTieringStorageGb(100, 100)).toBe(1);
  expect(defaultTieringStorageGb(8192, 10)).toBe(10);
});

describe('valuesOf', () => {
  it('returns null for what Nanaki does not manage', () => {
    expect(valuesOf(dragonflyInstance)).toBeNull();
  });

  it('contains the desired state', () => {
    const { desiredSpec } = redisInstance;
    const managed: InstanceDetail = {
      ...redisInstance,
      memoryMb: 1, // what the cluster still has
      desiredSpec: desiredSpec && {
        ...desiredSpec,
        engine: 'dragonfly',
        dragonfly: {
          shards: 4,
          snapshot: { cron: '0 * * * *', storageGb: 3, storageClassName: 's' },
        },
      },
    };
    expect(valuesOf(managed)).toEqual({
      engine: 'dragonfly',
      name: 'orders-cache',
      environmentId: redisInstance.environment?.id,
      teamId: redisInstance.team?.id,
      costCenterId: redisInstance.costCenter?.id,
      version: '8.2.1',
      memoryMb: 1536,
      replicas: 3,
      tls: true,
      config: [{ key: 'timeout', value: '300' }],
      reason: '',
      shards: 4,
      hasSnapshots: true,
      snapshotCron: '0 * * * *',
      snapshotStorageGb: 3,
      hasTiering: false,
      tieringStorageGb: null,
    });
    expect(valuesOf({ ...redisInstance, team: null })).toMatchObject({
      teamId: '',
      shards: null,
      hasSnapshots: false,
    });
  });
});

describe('toUpdateRequest', () => {
  const before = { ...dragonfly, snapshotCron: '0 3 * * *', config: redis.config };

  it('contains nothing if nothing has changed', () => {
    expect(toUpdateRequest(before, { ...before, config: [...before.config] })).toEqual({});
  });

  it.each<[Partial<InstanceValues>, object]>([
    [{ version: '9' }, { version: '9' }],
    [{ memoryMb: 2048 }, { memoryMb: 2048 }],
    [{ replicas: 5 }, { replicas: 5 }],
    [{ tls: false }, { tls: false }],
    [{ teamId: 't2' }, { teamId: 't2' }],
    [{ costCenterId: 'c2' }, { costCenterId: 'c2' }],
    [{ shards: 3 }, { dragonfly: { shards: 3 } }],
    [{ snapshotCron: '' }, { dragonfly: { snapshotCron: '' } }],
    [{ config: [] }, { config: {} }],
    [{ config: [{ key: 'timeout', value: '0' }] }, { config: { timeout: '0' } }],
    [{ config: [{ key: 'other', value: '300' }] }, { config: { other: '300' } }],
  ])('contains only what has changed: %o', (changed, request) => {
    expect(toUpdateRequest(before, { ...before, ...changed })).toEqual(request);
  });

  it('needs numbers', () => {
    expect(toUpdateRequest(before, { ...before, memoryMb: null })).toBeNull();
    expect(toUpdateRequest(before, { ...before, shards: null })).toBeNull();
    expect(toUpdateRequest(redis, { ...redis, shards: null })).not.toBeNull();
  });
});
