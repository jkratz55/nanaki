import Chip from '@mui/material/Chip';
import Tooltip from '@mui/material/Tooltip';

/** Marks an instance that was found on a cluster and not created by Nanaki. */
export function ManagedBadge() {
  return (
    <Tooltip title="Found on the cluster, not created by Nanaki. You can look into it and restart it, but not change or delete it here.">
      <Chip label="Unmanaged" variant="outlined" tabIndex={0} />
    </Tooltip>
  );
}
