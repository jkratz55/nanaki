import Step from '@mui/material/Step';
import StepLabel from '@mui/material/StepLabel';
import Stepper from '@mui/material/Stepper';
import Typography from '@mui/material/Typography';
import type { InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { QueryBoundary } from '@/components/QueryBoundary';
import { RelativeTime } from '@/components/RelativeTime';
import Skeleton from '@mui/material/Skeleton';
import { useCreation } from '../hooks/useCreation';
import { provisioningSteps, type StepState } from './provisioningSteps';

interface ProvisioningCardProps {
  instance: InstanceDetail;
}

const states: Record<StepState, string> = {
  done: 'Done',
  active: 'In progress',
  failed: 'Failed',
  waiting: 'Not started',
};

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
          <Stepper alternativeLabel aria-label="Steps until the instance is ready">
            {provisioningSteps(instance, change).map(({ label, state, at, message }) => (
              <Step
                key={label}
                active={state === 'active' || state === 'failed'}
                completed={state === 'done'}
                {...(state === 'active' && { 'aria-current': 'step' })}
              >
                <StepLabel
                  error={state === 'failed'}
                  optional={
                    <Typography variant="caption" color="textSecondary">
                      {at === null ? states[state] : <RelativeTime at={at} />}
                      {message !== '' && <br />}
                      {message}
                    </Typography>
                  }
                >
                  {label}
                </StepLabel>
              </Step>
            ))}
          </Stepper>
        )}
      </QueryBoundary>
    </DetailCard>
  );
}
