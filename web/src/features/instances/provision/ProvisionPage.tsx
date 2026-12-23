import GroupsOutlined from '@mui/icons-material/GroupsOutlined';
import LayersOutlined from '@mui/icons-material/LayersOutlined';
import Skeleton from '@mui/material/Skeleton';
import { useSearchParams } from 'react-router';
import { EmptyState } from '@/components/EmptyState';
import { PageHeader } from '@/components/PageHeader';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useFormCatalog } from '../form/useFormCatalog';
import { ProvisionForm } from './ProvisionForm';

/** Creates an instance (SPEC §15.7.2). */
export default function ProvisionPage() {
  const catalog = useFormCatalog();
  const [params] = useSearchParams();
  const engine = params.get('engine') === 'dragonfly' ? 'dragonfly' : 'redis';
  return (
    <>
      <PageHeader
        title="Provision an instance"
        breadcrumbs={[{ label: 'Instances', to: '/instances' }]}
      />
      <QueryBoundary
        query={catalog}
        skeleton={<Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(80) }} />}
      >
        {(loaded) => {
          if (loaded.teams.length === 0) {
            return (
              <EmptyState
                icon={<GroupsOutlined />}
                title="You are in no team yet"
                description="Every instance belongs to a team. Ask the owner of your team to add you, or Platform Engineering to create one."
              />
            );
          }
          if (loaded.environments.length === 0) {
            return (
              <EmptyState
                icon={<LayersOutlined />}
                title="There is no environment yet"
                description="Platform Engineering has to set up an environment before instances can be created."
              />
            );
          }
          return <ProvisionForm catalog={loaded} engine={engine} />;
        }}
      </QueryBoundary>
    </>
  );
}
