import type { InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { EngineLabel } from '@/components/EngineLabel';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { RelativeTime } from '@/components/RelativeTime';
import { formatMemory } from '@/lib/format';

interface ResourcesCardProps {
  instance: InstanceDetail;
}

/** What the instance has been given, and where it runs. */
export function ResourcesCard({ instance }: ResourcesCardProps) {
  const { engine, version, memoryMb, replicas, storageGb, dragonfly } = instance;
  const { cluster, namespace, costCenter, createdAt } = instance;
  const items = [
    { label: 'Version', value: <EngineLabel engine={engine} version={version} /> },
    { label: 'Memory per pod', value: memoryMb === 0 ? 'No limit' : formatMemory(memoryMb) },
    { label: 'Replicas', value: replicas },
  ];
  if (storageGb !== null) {
    items.push({ label: 'Storage per pod', value: `${storageGb} GiB` });
  }
  if (dragonfly !== null) {
    const { shards, snapshotCron, snapshotStorageGb, tieringStorageGb } = dragonfly;
    items.push(
      { label: 'Shards', value: shards },
      { label: 'Snapshots', value: describeSnapshots(snapshotCron, snapshotStorageGb) },
      {
        label: 'Tiering',
        value: tieringStorageGb === null ? 'Off' : `${tieringStorageGb} GiB per pod`,
      },
    );
  }
  items.push(
    { label: 'Cluster', value: cluster.name },
    { label: 'Namespace', value: namespace },
    {
      label: 'Cost center',
      value: costCenter === null ? 'None' : `${costCenter.code} · ${costCenter.name}`,
    },
    { label: 'Created', value: <RelativeTime at={createdAt} /> },
  );
  return (
    <DetailCard title="Resources">
      <KeyValueGrid items={items} />
    </DetailCard>
  );
}

function describeSnapshots(cron: string | null, storageGb: number | null): string {
  if (storageGb === null) {
    return 'None: the data is lost when all pods are gone';
  }
  const schedule = cron === null || cron === '' ? 'Without a schedule' : `${cron} (UTC)`;
  return `${schedule}, ${storageGb} GiB per pod`;
}
