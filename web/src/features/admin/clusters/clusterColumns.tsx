import WarningAmber from '@mui/icons-material/WarningAmber';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import type { GridColDef } from '@mui/x-data-grid';
import { Link as RouterLink } from 'react-router';
import type { Cluster } from '@/api/generated';
import { EnvironmentChip } from '@/components/EnvironmentChip';
import { RelativeTime } from '@/components/RelativeTime';
import { StatusChip } from '@/components/StatusChip';
import { CapabilityChips } from './CapabilityChips';
import { connectionStatus } from './connectionStatus';

/** The columns of the table of clusters. */
export const clusterColumns: GridColDef<Cluster>[] = [
  {
    field: 'name',
    headerName: 'Name',
    flex: 1,
    minWidth: 160,
    sortable: true,
    renderCell: ({ row: { id, displayName, warnings } }) => (
      <Stack direction="row" sx={{ alignItems: 'center', gap: 1, height: '100%' }}>
        <Link component={RouterLink} to={`/admin/clusters/${id}`} title={displayName} noWrap>
          {displayName}
        </Link>
        {warnings.length > 0 && (
          <Tooltip title={warnings.map(({ message }) => message).join(' ')}>
            <WarningAmber
              color="warning"
              fontSize="small"
              titleAccess="Something is not in order"
            />
          </Tooltip>
        )}
      </Stack>
    ),
  },
  {
    field: 'connected',
    headerName: 'Agent',
    width: 165,
    renderCell: ({ row }) => <StatusChip status={connectionStatus(row)} />,
  },
  {
    field: 'lastHeartbeatAt',
    headerName: 'Last heartbeat',
    width: 130,
    renderCell: ({ row: { lastHeartbeatAt } }) =>
      lastHeartbeatAt === null ? '–' : <RelativeTime at={lastHeartbeatAt} />,
  },
  {
    field: 'environment',
    headerName: 'Environment',
    width: 150,
    renderCell: ({ row: { environment } }) =>
      environment === null ? '–' : <EnvironmentChip environment={environment} />,
  },
  {
    field: 'instanceCounts',
    headerName: 'Instances',
    width: 145,
    valueGetter: (_, { instanceCounts: { managed, unmanaged } }) =>
      unmanaged === 0 ? `${managed}` : `${managed} + ${unmanaged} unmanaged`,
  },
  {
    field: 'agentVersion',
    headerName: 'Agent version',
    width: 125,
    valueGetter: (_, { agentVersion }) => agentVersion ?? '–',
  },
  {
    field: 'kubernetesVersion',
    headerName: 'Kubernetes',
    width: 110,
    valueGetter: (_, { kubernetesVersion }) => kubernetesVersion ?? '–',
  },
  {
    field: 'capabilities',
    headerName: 'Supports',
    width: 250,
    renderCell: ({ row }) => <CapabilityChips capabilities={row.capabilities} />,
  },
];
