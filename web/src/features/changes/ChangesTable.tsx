import type { ReactNode } from 'react';
import OpenInNew from '@mui/icons-material/OpenInNew';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import type { GridColDef } from '@mui/x-data-grid';
import { Link as RouterLink } from 'react-router';
import type { ChangeRequest } from '@/api/generated';
import { useEnvironments } from '@/api/hooks/useEnvironments';
import { DataTable, type TableView } from '@/components/DataTable';
import { EngineIcon } from '@/components/EngineIcon';
import { EnvironmentChip } from '@/components/EnvironmentChip';
import { RelativeTime } from '@/components/RelativeTime';
import { StatusChip } from '@/components/StatusChip';
import { changeTypes } from './changeActions';

interface ChangesTableProps {
  rows: readonly ChangeRequest[];
  total: number;
  view: TableView;
  onViewChange: (view: TableView) => void;
  isLoading: boolean;
  empty: ReactNode;
}

const columns: GridColDef<ChangeRequest>[] = [
  {
    field: 'instance',
    headerName: 'Instance',
    flex: 1,
    minWidth: 200,
    sortable: false,
    renderCell: ({ row: { id, instance } }) => (
      <Stack direction="row" sx={{ alignItems: 'center', gap: 1, height: '100%' }}>
        <EngineIcon engine={instance.engine} />
        <Link component={RouterLink} to={`/changes/${id}`} title={instance.name} noWrap>
          {instance.name}
        </Link>
      </Stack>
    ),
  },
  {
    field: 'type',
    headerName: 'Type',
    width: 110,
    sortable: false,
    valueGetter: (_, row) => changeTypes[row.type],
  },
  {
    field: 'status',
    headerName: 'Status',
    width: 190,
    sortable: false,
    renderCell: ({ row }) => <StatusChip status={row.status} />,
  },
  {
    field: 'environment',
    headerName: 'Environment',
    width: 160,
    sortable: false,
    renderCell: ({ row }) => <ChangeEnvironment change={row} />,
  },
  {
    field: 'requestedBy',
    headerName: 'Requested by',
    width: 170,
    sortable: false,
    valueGetter: (_, row) => row.requestedBy?.name ?? 'In Git',
  },
  {
    field: 'createdAt',
    headerName: 'Created',
    width: 140,
    renderCell: ({ row }) => <RelativeTime at={row.createdAt} />,
  },
  {
    field: 'pullRequest',
    headerName: 'Pull request',
    width: 120,
    sortable: false,
    renderCell: ({ row: { pullRequest } }) =>
      pullRequest && (
        <Link
          href={pullRequest.url}
          target="_blank"
          rel="noopener"
          sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}
        >
          {pullRequest.id}
          <OpenInNew fontSize="inherit" />
        </Link>
      ),
  },
];

/** The change requests of the current page, one per row. */
export function ChangesTable(props: ChangesTableProps) {
  return <DataTable label="Changes" columns={columns} {...props} />;
}

/** A change request contains only the technical name of its environment. */
function ChangeEnvironment({ change }: { change: ChangeRequest }) {
  const environments = useEnvironments().data?.items;
  const name = (change.specAfter ?? change.specBefore)?.environment;
  const environment = environments?.find((each) => each.name === name);
  return environment === undefined ? name : <EnvironmentChip environment={environment} />;
}
