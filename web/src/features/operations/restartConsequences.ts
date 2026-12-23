import type { InstanceDetail } from '@/api/generated';

/** What a restart means for the users of an instance. */
export interface RestartConsequences {
  text: string;
  isDataLost: boolean;
}

/** Says what happens when all pods of an instance are replaced (SPEC §11.8.1). */
export function restartConsequences(
  instance: Pick<InstanceDetail, 'resourceKind' | 'replicas' | 'dragonfly'>,
): RestartConsequences {
  const { resourceKind, replicas, dragonfly } = instance;
  if (replicas > 1) {
    return {
      text:
        resourceKind === 'redis_ha_release'
          ? 'The pods are replaced one at a time. Whenever it is the turn of the current master, clients lose their connections and have to connect again.'
          : 'The pods are replaced one at a time, the master last. When another pod takes over from it, clients lose their connections once and have to connect again.',
      isDataLost: false,
    };
  }
  const text = 'There is only one pod. The instance cannot be reached until the new one is ready.';
  if (dragonfly === null) {
    return { text, isDataLost: false };
  }
  return dragonfly.snapshotStorageGb === null
    ? { text, isDataLost: true }
    : { text: `${text} The data is saved before and loaded again afterwards.`, isDataLost: false };
}
