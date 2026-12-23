import CloudOffOutlined from '@mui/icons-material/CloudOffOutlined';
import Chip from '@mui/material/Chip';
import Tooltip from '@mui/material/Tooltip';
import { formatDateTime } from '@/lib/time';

interface StaleBadgeProps {
  /** When the instance's cluster was last connected, if that is known. */
  disconnectedAt?: string | null | undefined;
}

/**
 * Marks what is shown of an instance as possibly outdated, because its cluster is not
 * connected. Show it if the instance is `stale`, never because `observedAt` is long ago:
 * nothing is reported about instances that do not change (SPEC §6.9).
 */
export function StaleBadge({ disconnectedAt }: StaleBadgeProps) {
  const since = disconnectedAt ? ` since ${formatDateTime(disconnectedAt)}` : '';
  return (
    <Tooltip title={`Cluster disconnected${since}; showing last known state`}>
      <Chip
        label="Cluster offline"
        color="warning"
        icon={<CloudOffOutlined />}
        variant="outlined"
        tabIndex={0}
      />
    </Tooltip>
  );
}
