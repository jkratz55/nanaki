import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { getCluster } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { LoadingPage } from '@/components/LoadingPage';
import { QueryBoundary } from '@/components/QueryBoundary';
import { ClusterView } from './ClusterView';

/** Shows a cluster and the tokens of its Agent (SPEC §15.7.6). */
export default function ClusterPage() {
  const { id = '' } = useParams();
  const cluster = useQuery({
    queryKey: queryKeys.clusters.detail(id),
    queryFn: ({ signal }) => getCluster({ path: { id }, signal }),
  });
  return (
    <QueryBoundary query={cluster} skeleton={<LoadingPage />}>
      {(loaded) => <ClusterView cluster={loaded} />}
    </QueryBoundary>
  );
}
