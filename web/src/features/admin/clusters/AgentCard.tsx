import type { Cluster } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { RelativeTime } from '@/components/RelativeTime';
import { CapabilityChips } from './CapabilityChips';

interface AgentCardProps {
  cluster: Cluster;
}

/** What the Agent of a cluster has reported. */
export function AgentCard({ cluster }: AgentCardProps) {
  const { connected, connectedAt, disconnectedAt, lastHeartbeatAt, capabilities } = cluster;
  const since = connected ? connectedAt : disconnectedAt;
  return (
    <DetailCard title="Agent">
      <KeyValueGrid
        items={[
          {
            label: connected ? 'Connected' : 'Disconnected',
            value: since === null ? 'Never connected' : <RelativeTime at={since} />,
          },
          {
            label: 'Last heartbeat',
            value: lastHeartbeatAt === null ? '–' : <RelativeTime at={lastHeartbeatAt} />,
          },
          { label: 'Agent version', value: cluster.agentVersion ?? '–' },
          { label: 'Kubernetes version', value: cluster.kubernetesVersion ?? '–' },
          { label: 'Supports', value: <CapabilityChips capabilities={capabilities} /> },
          { label: 'Watches', value: describeNamespaces(capabilities?.watchNamespaces) },
        ]}
      />
    </DetailCard>
  );
}

function describeNamespaces(namespaces: string[] | undefined): string {
  if (namespaces === undefined) {
    return 'Unknown';
  }
  return namespaces.length === 0 ? 'All namespaces' : namespaces.join(', ');
}
