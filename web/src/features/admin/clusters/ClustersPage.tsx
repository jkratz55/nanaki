import Hub from '@mui/icons-material/Hub';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listClusters } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { EmptyState } from '@/components/EmptyState';
import { PagedTable } from '@/components/PagedTable';
import { PageHeader } from '@/components/PageHeader';
import { useAddress } from '@/lib/useAddress';
import { useDialog } from '@/lib/useDialog';
import { NewButton } from '../NewButton';
import { clusterColumns } from './clusterColumns';
import { ClusterDialog } from './ClusterDialog';

/** Lists the clusters and whether their Agents are connected (SPEC §15.7.6). */
export default function ClustersPage() {
  const { params, view, setView } = useAddress();
  const creation = useDialog();
  const query = { ...view, sort: params.get('sort') === '-name' ? '-name' : 'name' } as const;
  const clusters = useQuery({
    queryKey: queryKeys.clusters.list(query),
    queryFn: ({ signal }) => listClusters({ query, signal }),
    placeholderData: keepPreviousData,
  });
  return (
    <>
      <PageHeader
        title="Clusters"
        actions={
          <NewButton
            label="New cluster"
            onClick={() => {
              creation.open();
            }}
          />
        }
      />
      <PagedTable
        label="Clusters"
        columns={clusterColumns}
        query={clusters}
        view={query}
        onViewChange={setView}
        empty={
          <EmptyState
            icon={<Hub />}
            title="There are no clusters yet"
            description="Add a cluster, create a token for its Agent, and give it an environment."
          />
        }
      />
      <ClusterDialog isOpen={creation.isOpen} onClose={creation.close} />
    </>
  );
}
