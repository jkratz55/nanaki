import type { Cluster } from '@/api/generated';
import type { Status } from '@/components/statuses';

/** Says whether the Agent of a cluster is connected, or has ever been. */
export function connectionStatus({ connected, connectedAt }: Cluster): Status {
  if (connected) {
    return 'connected';
  }
  return connectedAt === null ? 'never_connected' : 'disconnected';
}
