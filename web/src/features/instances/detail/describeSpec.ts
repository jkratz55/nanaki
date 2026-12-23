import type { InstanceDetail, InstanceSpec } from '@/api/generated';
import { engineNames } from '@/components/engineNames';
import { describeCron } from '@/lib/cron';
import { formatMemory } from '@/lib/format';

/** Properties that belong together. */
export interface SpecGroup {
  title: string;
  items: { label: string; value: string }[];
}

/**
 * Describes what an instance should be like, grouped as in the form for new instances.
 *
 * @param names Has the names that people know, instead of those in the spec.
 */
export function describeSpec(
  spec: InstanceSpec,
  names: Pick<InstanceDetail, 'environment' | 'team' | 'costCenter'>,
): SpecGroup[] {
  const { engine, redis, dragonfly } = spec;
  const settings = Object.entries(spec.config ?? {});
  const sizing = [
    { label: 'Version', value: spec.version },
    { label: 'Memory per pod', value: formatMemory(spec.memoryMb) },
    { label: 'Replicas', value: `${spec.replicas}` },
  ];
  if (redis !== undefined) {
    sizing.push({ label: 'Storage per pod', value: `${redis.storageGb} GiB` });
  }
  if (dragonfly !== undefined) {
    sizing.push({ label: 'Shards', value: `${dragonfly.shards}` });
  }
  return [
    {
      title: 'Basics',
      items: [
        { label: 'Name', value: spec.name },
        { label: 'Engine', value: engineNames[engine] },
        { label: 'Environment', value: names.environment?.displayName ?? spec.environment },
        { label: 'Team', value: names.team?.name ?? spec.team },
        {
          label: 'Cost center',
          value:
            names.costCenter === null
              ? spec.costCenter
              : `${names.costCenter.code} · ${names.costCenter.name}`,
        },
      ],
    },
    { title: 'Sizing', items: sizing },
    ...(dragonfly === undefined ? [] : [describeDurability(dragonfly)]),
    { title: 'Security', items: [{ label: 'TLS', value: spec.tls ? 'On' : 'Off' }] },
    {
      title: 'Advanced configuration',
      items:
        settings.length === 0
          ? [{ label: 'Settings', value: 'None, the defaults apply' }]
          : settings.map(([label, value]) => ({ label, value: value === '' ? '(empty)' : value })),
    },
  ];
}

function describeDurability({
  snapshot,
  tiering,
}: NonNullable<InstanceSpec['dragonfly']>): SpecGroup {
  const items =
    snapshot === undefined
      ? [{ label: 'Snapshots', value: 'Off' }]
      : [
          { label: 'Snapshots', value: describeSchedule(snapshot.cron) },
          { label: 'Snapshot storage per pod', value: `${snapshot.storageGb} GiB` },
        ];
  const storage = tiering === undefined ? 'Off' : `${tiering.storageGb} GiB per pod`;
  return { title: 'Durability', items: [...items, { label: 'Tiering', value: storage }] };
}

function describeSchedule(cron: string): string {
  if (cron === '') {
    return 'On shutdown only';
  }
  const words = describeCron(cron);
  return words === null ? `${cron} (UTC)` : `${words} (${cron})`;
}
