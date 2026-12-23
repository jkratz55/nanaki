import MuiStep from '@mui/material/Step';
import StepLabel from '@mui/material/StepLabel';
import Stepper from '@mui/material/Stepper';
import Typography from '@mui/material/Typography';
import { RelativeTime } from './RelativeTime';

/** How far a step is. `failed` means that nothing after it will happen. */
export type StepState = 'done' | 'active' | 'failed' | 'waiting';

/** A step on the way to something that takes a while. */
export interface Step {
  label: string;
  state: StepState;
  /** When it was done, if that is known. */
  at: string | null;
  /** Who did it, why it takes long or why it has failed. */
  message: string;
}

interface ProgressStepsProps {
  /** What the steps lead to, for screen readers. */
  label: string;
  steps: readonly Step[];
}

const states: Record<StepState, string> = {
  done: 'Done',
  active: 'In progress',
  failed: 'Failed',
  waiting: 'Not started',
};

/** Shows how far something is that takes several steps. */
export function ProgressSteps({ label, steps }: ProgressStepsProps) {
  return (
    <Stepper alternativeLabel aria-label={label}>
      {steps.map(({ label: name, state, at, message }) => (
        <MuiStep
          key={name}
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
            {name}
          </StepLabel>
        </MuiStep>
      ))}
    </Stepper>
  );
}
