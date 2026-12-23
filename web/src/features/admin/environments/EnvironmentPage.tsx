import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { getEnvironment } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { LoadingPage } from '@/components/LoadingPage';
import { QueryBoundary } from '@/components/QueryBoundary';
import { EnvironmentEditor } from './EnvironmentEditor';

/** Shows the settings of an environment and changes them (SPEC §15.7.6). */
export default function EnvironmentPage() {
  const { id = '' } = useParams();
  const environment = useQuery({
    queryKey: queryKeys.admin.environments.detail(id),
    queryFn: ({ signal }) => getEnvironment({ path: { id }, signal }),
  });
  return (
    <QueryBoundary query={environment} skeleton={<LoadingPage />}>
      {(loaded) => <EnvironmentEditor key={loaded.id} environment={loaded} />}
    </QueryBoundary>
  );
}
