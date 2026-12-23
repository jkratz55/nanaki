import type { ReactNode } from 'react';
import Chip from '@mui/material/Chip';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import type { GridColDef } from '@mui/x-data-grid';
import { Link as RouterLink } from 'react-router';
import type { InstanceSummary } from '@/api/generated';
import { DataTable, type TableView } from '@/components/DataTable';
import { EngineIcon } from '@/components/EngineIcon';
import { EnvironmentChip } from '@/components/EnvironmentChip';
import { ManagedBadge } from '@/components/ManagedBadge';
import { RelativeTime } from '@/components/RelativeTime';
import { StaleBadge } from '@/components/StaleBadge';
import { StatusChip } from '@/components/StatusChip';
import { statuses } from '@/components/statuses';
import { formatMemory } from '@/lib/format';

interface InstancesTableProps {
  rows: readonly InstanceSummary[];
  total: number;
  view: TableView;
  onViewChange: (view: TableView) => void;
  isLoading: boolean;
  empty: ReactNode;
}

const cell = { alignItems: 'center', gap: 1, height: '100%' };

// The names of the sortable columns are those of the API. Next to the navigation, all but the
// last fit into a window that is 1440 pixels wide.
const columns: GridColDef<InstanceSummary>[] = [
  {
    field: 'name',
    headerName: 'Name',
    flex: 1,
    minWidth: 250,
    renderCell: ({ row }) => (
      <Stack direction="row" sx={cell}>
        <EngineIcon engine={row.engine} />
        <Link component={RouterLink} to={`/instances/${row.id}`} title={row.name} noWrap>
          {row.name}
        </Link>
        {!row.managed && <ManagedBadge />}
      </Stack>
    ),
  },
  {
    field: 'status',
    headerName: 'Status',
    width: 245,
    renderCell: ({ row }) => (
      <Stack direction="row" sx={cell}>
        <StatusChip status={row.status} />
        {row.stale && <StaleBadge disconnectedAt={row.cluster.disconnectedAt} />}
      </Stack>
    ),
  },
  {
    field: 'environment',
    headerName: 'Environment',
    width: 140,
    sortable: false,
    renderCell: ({ row }) =>
      // A cluster on which Nanaki creates nothing belongs to no environment.
      row.environment === null ? (
        row.cluster.name
      ) : (
        <EnvironmentChip environment={row.environment} />
      ),
  },
  {
    field: 'team',
    headerName: 'Team',
    width: 100,
    sortable: false,
    valueGetter: (_, row) => row.team?.name ?? '–',
  },
  { field: 'version', headerName: 'Version', width: 80 },
  {
    field: 'memoryMb',
    headerName: 'Memory',
    width: 95,
    valueFormatter: (value: number) => (value === 0 ? '–' : formatMemory(value)),
  },
  {
    field: 'replicas',
    headerName: 'Replicas',
    description: 'Ready / wanted',
    width: 80,
    sortable: false,
    valueGetter: (_, row) => `${row.readyReplicas}/${row.replicas}`,
  },
  {
    field: 'openChangeRequest',
    headerName: 'Pending change',
    width: 155,
    sortable: false,
    renderCell: ({ row: { openChangeRequest: change } }) =>
      change && (
        <Chip
          component={RouterLink}
          to={`/changes/${change.id}`}
          clickable
          variant="outlined"
          label={statuses[change.status].label}
        />
      ),
  },
  {
    field: 'createdAt',
    headerName: 'Created',
    width: 130,
    renderCell: ({ row }) => <RelativeTime at={row.createdAt} />,
  },
];

/** The instances of the current page, one per row. */
export function InstancesTable(props: InstancesTableProps) {
  return <DataTable label="Instances" columns={columns} {...props} />;
}
