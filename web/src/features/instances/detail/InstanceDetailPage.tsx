import SearchOffOutlined from '@mui/icons-material/SearchOffOutlined';
import Button from '@mui/material/Button';
import { Link, useParams } from 'react-router';
import { ApiError } from '@/api/ApiError';
import { EmptyState } from '@/components/EmptyState';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useInstance } from '../hooks/useInstance';
import { InstanceBanners } from './InstanceBanners';
import { InstanceDetailSkeleton } from './InstanceDetailSkeleton';
import { InstanceHeader } from './InstanceHeader';
import { InstanceTabs } from './InstanceTabs';

/** Shows everything about one instance (SPEC §15.7.3). */
export default function InstanceDetailPage() {
  const { id = '' } = useParams();
  const query = useInstance(id);
  if (query.error instanceof ApiError && query.error.status === 404) {
    return (
      <EmptyState
        icon={<SearchOffOutlined />}
        title="Instance not found"
        description="It does not exist, or it belongs to a team that you are not a member of."
        action={
          <Button component={Link} to="/instances" variant="contained">
            Go to the instances
          </Button>
        }
      />
    );
  }
  return (
    <QueryBoundary query={query} skeleton={<InstanceDetailSkeleton />}>
      {(instance) => (
        // Nothing on the page, such as a password, may outlast a change to another instance.
        <article key={instance.id}>
          <InstanceHeader instance={instance} />
          <InstanceBanners instance={instance} />
          <InstanceTabs instance={instance} />
        </article>
      )}
    </QueryBoundary>
  );
}
