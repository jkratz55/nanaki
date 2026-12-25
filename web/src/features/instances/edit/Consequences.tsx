import Alert from '@mui/material/Alert';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { DerivedSpec } from '@/api/generated';
import { FormSection } from '@/components/form/FormSection';
import type { Acknowledgements } from '../form/instanceValues';

interface ConsequencesProps {
  /** What the Portal says about the change, or null as long as there is none. */
  derived: DerivedSpec | null;
  acknowledged: Acknowledgements;
  onAcknowledge: (acknowledged: Acknowledgements) => void;
}

/** What the change brings about. The user has to agree to what is easily overlooked. */
export function Consequences({ derived, acknowledged, onAcknowledge }: ConsequencesProps) {
  const needsApproval = derived?.mergePolicy === 'approval';
  return (
    <FormSection title="What will happen">
      {derived === null ? (
        <Typography variant="body2" color="textSecondary">
          Nothing yet: change something above.
        </Typography>
      ) : (
        <Stack aria-live="polite" sx={{ gap: 1 }}>
          {derived.changes.map(({ code, message }) => {
            switch (code) {
              case 'tls_protocol_change':
                return (
                  <Alert key={code} severity="warning">
                    {message}
                    <FormControlLabel
                      sx={{ display: 'flex' }}
                      label="The clients are prepared for this"
                      control={
                        <Checkbox
                          checked={acknowledged.tlsChange}
                          onChange={(_, tlsChange) => {
                            onAcknowledge({ ...acknowledged, tlsChange });
                          }}
                        />
                      }
                    />
                  </Alert>
                );
              case 'data_loss':
                return (
                  <Alert key={code} severity="error">
                    {message}
                    <FormControlLabel
                      sx={{ display: 'flex' }}
                      label="The data is not needed any more"
                      control={
                        <Checkbox
                          checked={acknowledged.dataLoss}
                          onChange={(_, dataLoss) => {
                            onAcknowledge({ ...acknowledged, dataLoss });
                          }}
                        />
                      }
                    />
                  </Alert>
                );
              case 'manual_edits_overwritten':
                return (
                  <Alert key={code} severity="warning">
                    {message}
                    <FormControlLabel
                      sx={{ display: 'flex' }}
                      label="Overwrite what was edited by hand"
                      control={
                        <Checkbox
                          checked={acknowledged.overwrite}
                          onChange={(_, overwrite) => {
                            onAcknowledge({ ...acknowledged, overwrite });
                          }}
                        />
                      }
                    />
                  </Alert>
                );
              default:
                return (
                  <Alert
                    key={code}
                    severity={code === 'downtime_single_replica' ? 'warning' : 'info'}
                  >
                    {message}
                  </Alert>
                );
            }
          })}
          <Typography variant="body2" color="textSecondary">
            {needsApproval
              ? 'A pull request will be opened and must be approved before it is applied.'
              : 'A pull request will be opened and merged automatically.'}
          </Typography>
        </Stack>
      )}
    </FormSection>
  );
}
