import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Link as RouterLink } from 'react-router';
import type { LicensedInstance } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { ManagedBadge } from '@/components/ManagedBadge';
import { PlainTable, type PlainColumn } from '@/components/PlainTable';

interface LicensedInstancesCardProps {
  instances: readonly LicensedInstance[];
}

const columns: PlainColumn<LicensedInstance>[] = [
  {
    header: 'Instance',
    render: ({ id, name, managed }) => (
      <Stack direction="row" sx={{ alignItems: 'center', gap: 1 }}>
        <Link component={RouterLink} to={`/instances/${id}`}>
          {name}
        </Link>
        {!managed && <ManagedBadge />}
      </Stack>
    ),
  },
  { header: 'Cluster', render: ({ cluster }) => cluster },
  { header: 'Version', render: ({ version }) => version },
  { header: 'vCPUs', isNumber: true, render: ({ vcpus }) => vcpus },
];

/** The instances that count, the largest first. */
export function LicensedInstancesCard({ instances }: LicensedInstancesCardProps) {
  return (
    <DetailCard title="Instances that count">
      {instances.length === 0 ? (
        <Typography variant="body2" color="textSecondary">
          No instance has a version of Dragonfly that the license limits.
        </Typography>
      ) : (
        <PlainTable
          label="Instances that count"
          columns={columns}
          rows={instances}
          keyOf={({ id }) => id}
        />
      )}
    </DetailCard>
  );
}
