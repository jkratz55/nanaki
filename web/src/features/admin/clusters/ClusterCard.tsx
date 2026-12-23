import Link from '@mui/material/Link';
import { Link as RouterLink } from 'react-router';
import type { Cluster } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { KeyValueGrid } from '@/components/KeyValueGrid';

interface ClusterCardProps {
  cluster: Cluster;
}

/** What a cluster is and what it is used for. */
export function ClusterCard({ cluster }: ClusterCardProps) {
  const { id, name, description, environment, instanceCounts } = cluster;
  return (
    <DetailCard title="Cluster">
      <KeyValueGrid
        items={[
          { label: 'Identifier', value: name },
          { label: 'Description', value: description === '' ? '–' : description },
          {
            label: 'Environment',
            value:
              environment === null ? (
                <Link component={RouterLink} to={`/admin/environments/new?cluster=${id}`}>
                  None yet. Create one
                </Link>
              ) : (
                <Link component={RouterLink} to={`/admin/environments/${environment.id}`}>
                  {environment.displayName}
                </Link>
              ),
          },
          { label: 'Managed instances', value: instanceCounts.managed },
          { label: 'Unmanaged instances', value: instanceCounts.unmanaged },
        ]}
      />
    </DetailCard>
  );
}
