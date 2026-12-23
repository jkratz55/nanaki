import Skeleton from '@mui/material/Skeleton';
import type { InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { ProgressSteps } from '@/components/ProgressSteps';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useCreation } from '../hooks/useCreation';
import { provisioningSteps } from './provisioningSteps';

interface ProvisioningCardProps {
  instance: InstanceDetail;
}

/** Shows how far a new instance is on its way until it can be used for the first time. */
export function ProvisioningCard({ instance }: ProvisioningCardProps) {
  const creation = useCreation(instance.id);
  return (
    <DetailCard title="Provisioning">
      <QueryBoundary
        query={creation}
        skeleton={<Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(8) }} />}
      >
        {(change) => (
          <ProgressSteps
            label="Steps until the instance is ready"
            steps={provisioningSteps(instance, change)}
          />
        )}
      </QueryBoundary>
    </DetailCard>
  );
}
