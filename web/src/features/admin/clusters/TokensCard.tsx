import { useMemo } from 'react';
import Key from '@mui/icons-material/Key';
import Button from '@mui/material/Button';
import type { GridColDef } from '@mui/x-data-grid';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listClusterTokens, type Cluster, type ClusterToken } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { DetailCard } from '@/components/DetailCard';
import { EmptyState } from '@/components/EmptyState';
import { PagedTable } from '@/components/PagedTable';
import { RelativeTime } from '@/components/RelativeTime';
import { StatusChip } from '@/components/StatusChip';
import { useAddress } from '@/lib/useAddress';
import { useDialog } from '@/lib/useDialog';
import { CreateToken } from './CreateToken';
import { RevokeTokenDialog } from './RevokeTokenDialog';

interface TokensCardProps {
  cluster: Cluster;
}

/** The tokens with which the Agent of a cluster signs in. */
export function TokensCard({ cluster }: TokensCardProps) {
  const { id } = cluster;
  const { view, setView } = useAddress();
  const { open, ...revoking } = useDialog<ClusterToken>();
  const tokens = useQuery({
    queryKey: queryKeys.clusters.tokenPage(id, view),
    queryFn: ({ signal }) => listClusterTokens({ path: { id }, query: view, signal }),
    placeholderData: keepPreviousData,
  });
  const columns = useMemo(
    () => [
      ...dataColumns,
      {
        field: 'actions',
        headerName: 'Actions',
        width: 100,
        renderCell: ({ row }) =>
          row.revokedAt === null && (
            <Button
              size="small"
              color="error"
              aria-label={`Revoke: ${row.description}`}
              onClick={() => {
                open(row);
              }}
            >
              Revoke
            </Button>
          ),
      } satisfies GridColDef<ClusterToken>,
    ],
    [open],
  );
  return (
    <DetailCard title="Agent tokens">
      <PagedTable
        label="Agent tokens"
        columns={columns}
        query={tokens}
        view={view}
        onViewChange={setView}
        empty={
          <EmptyState
            icon={<Key />}
            title="There are no tokens yet"
            description="The Agent of this cluster needs one to connect."
          />
        }
      />
      <CreateToken cluster={cluster} />
      {revoking.target !== undefined && (
        <RevokeTokenDialog
          cluster={cluster}
          token={revoking.target}
          isOpen={revoking.isOpen}
          onClose={revoking.close}
        />
      )}
    </DetailCard>
  );
}

const dataColumns: GridColDef<ClusterToken>[] = [
  { field: 'description', headerName: 'Description', flex: 1, minWidth: 200 },
  {
    field: 'createdAt',
    headerName: 'Created',
    width: 150,
    renderCell: ({ row }) => <RelativeTime at={row.createdAt} />,
  },
  {
    field: 'createdBy',
    headerName: 'Created by',
    width: 180,
    valueGetter: (_, row) => row.createdBy?.name ?? '–',
  },
  {
    field: 'lastUsedAt',
    headerName: 'Last used',
    width: 150,
    renderCell: ({ row: { lastUsedAt } }) =>
      lastUsedAt === null ? 'Never' : <RelativeTime at={lastUsedAt} />,
  },
  {
    field: 'revokedAt',
    headerName: 'Status',
    width: 120,
    renderCell: ({ row }) => <StatusChip status={row.revokedAt === null ? 'active' : 'revoked'} />,
  },
];
