import Add from '@mui/icons-material/Add';
import Lan from '@mui/icons-material/Lan';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import Link from '@mui/material/Link';
import type { GridColDef } from '@mui/x-data-grid';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Link as RouterLink } from 'react-router';
import { listEnvironments, type Environment } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { EmptyState } from '@/components/EmptyState';
import { engineNames } from '@/components/engineNames';
import { PagedTable } from '@/components/PagedTable';
import { PageHeader } from '@/components/PageHeader';
import { StatusChip } from '@/components/StatusChip';
import { useAddress } from '@/lib/useAddress';
import { mergePolicyNames } from './mergePolicyNames';

const columns: GridColDef<Environment>[] = [
  {
    field: 'displayName',
    headerName: 'Name',
    flex: 1,
    minWidth: 180,
    renderCell: ({ row: { id, displayName } }) => (
      <Link component={RouterLink} to={`/admin/environments/${id}`} title={displayName}>
        {displayName}
      </Link>
    ),
  },
  { field: 'name', headerName: 'Identifier', width: 150 },
  {
    field: 'cluster',
    headerName: 'Cluster',
    width: 180,
    renderCell: ({ row: { cluster } }) => (
      <Link component={RouterLink} to={`/admin/clusters/${cluster.id}`} color="inherit">
        {cluster.name}
      </Link>
    ),
  },
  {
    field: 'production',
    headerName: 'Production',
    width: 120,
    renderCell: ({ row }) => row.settings.production && <Chip label="PROD" color="secondary" />,
  },
  {
    field: 'mergePolicy',
    headerName: 'Changes',
    width: 170,
    valueGetter: (_, row) => mergePolicyNames[row.settings.mergePolicy],
  },
  {
    field: 'engines',
    headerName: 'Offers',
    width: 170,
    valueGetter: (_, { settings }) =>
      (['redis', 'dragonfly'] as const)
        .filter((engine) => settings[engine].enabled)
        .map((engine) => engineNames[engine])
        .join(', ') || 'Nothing',
  },
  {
    field: 'active',
    headerName: 'Status',
    width: 120,
    renderCell: ({ row }) => <StatusChip status={row.active ? 'active' : 'inactive'} />,
  },
];

/** Lists the environments in which instances can be provisioned (SPEC §15.7.6). */
export default function EnvironmentsPage() {
  const { view, setView } = useAddress();
  const environments = useQuery({
    queryKey: queryKeys.admin.environments.list(view),
    queryFn: ({ signal }) => listEnvironments({ query: view, signal }),
    placeholderData: keepPreviousData,
  });
  return (
    <>
      <PageHeader
        title="Environments"
        actions={
          <Button
            component={RouterLink}
            to="/admin/environments/new"
            variant="contained"
            startIcon={<Add />}
          >
            New environment
          </Button>
        }
      />
      <PagedTable
        label="Environments"
        columns={columns}
        query={environments}
        view={view}
        onViewChange={setView}
        empty={
          <EmptyState
            icon={<Lan />}
            title="There are no environments yet"
            description="An environment makes a cluster available and says what is possible there."
          />
        }
      />
    </>
  );
}
