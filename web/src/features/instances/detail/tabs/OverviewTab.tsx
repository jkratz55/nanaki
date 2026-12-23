import Grid from '@mui/material/Grid';
import type { InstanceDetail } from '@/api/generated';
import { ConnectionCard } from '../ConnectionCard';
import { CredentialsCard } from '../CredentialsCard';
import { ProvisioningCard } from '../ProvisioningCard';
import { ResourcesCard } from '../ResourcesCard';
import { StatusCard } from '../StatusCard';
import { TopologyCard } from '../TopologyCard';

interface OverviewTabProps {
  instance: InstanceDetail;
}

/** How an instance is, how to connect to it and what it consists of. */
export function OverviewTab({ instance }: OverviewTabProps) {
  const half = { xs: 12, md: 6 };
  // Instances that Nanaki did not create were there before it knew them.
  const isBeingCreated =
    instance.managed && instance.firstReadyAt === null && instance.status !== 'deleted';
  return (
    <Grid container spacing={2}>
      {isBeingCreated && (
        <Grid size={12}>
          <ProvisioningCard instance={instance} />
        </Grid>
      )}
      <Grid size={half}>
        <StatusCard instance={instance} />
      </Grid>
      <Grid size={half}>
        <ConnectionCard instance={instance} />
      </Grid>
      <Grid size={half}>
        <CredentialsCard instance={instance} />
      </Grid>
      <Grid size={half}>
        <ResourcesCard instance={instance} />
      </Grid>
      <Grid size={12}>
        <TopologyCard instance={instance} />
      </Grid>
    </Grid>
  );
}
