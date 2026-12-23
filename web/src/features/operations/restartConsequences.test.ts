import { describe, expect, it } from 'vitest';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { restartConsequences } from './restartConsequences';

describe('restartConsequences', () => {
  it('announces one failover if there are replicas', () => {
    for (const instance of [redisInstance, { ...dragonflyInstance, replicas: 2 }]) {
      const { text, isDataLost } = restartConsequences(instance);
      expect(text).toMatch(/the master last.*lose their connections once/);
      expect(isDataLost).toBe(false);
    }
  });

  it('does not know the order of the pods in a Helm release', () => {
    const { text } = restartConsequences({ ...redisInstance, resourceKind: 'redis_ha_release' });
    expect(text).toMatch(/Whenever it is the turn of the current master/);
  });

  it('announces a downtime if there is only one pod', () => {
    const single = { ...dragonflyInstance, replicas: 1 };
    const { text, isDataLost } = restartConsequences(single);
    expect(text).toMatch(/cannot be reached.*loaded again/);
    expect(isDataLost).toBe(false);
    expect(restartConsequences({ ...redisInstance, replicas: 1 })).toEqual({
      text: 'There is only one pod. The instance cannot be reached until the new one is ready.',
      isDataLost: false,
    });
  });

  it('warns if the only copy of the data is in memory', () => {
    const dragonfly = {
      shards: 1,
      snapshotCron: null,
      snapshotStorageGb: null,
      tieringStorageGb: null,
    };
    expect(restartConsequences({ ...dragonflyInstance, replicas: 1, dragonfly }).isDataLost).toBe(
      true,
    );
    expect(restartConsequences({ ...dragonflyInstance, replicas: 2, dragonfly }).isDataLost).toBe(
      false,
    );
  });
});
