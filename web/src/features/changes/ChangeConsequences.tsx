import Alert, { type AlertProps } from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import type { ChangeRequest, Consequence } from '@/api/generated';

interface ChangeConsequencesProps {
  change: Pick<ChangeRequest, 'consequences'>;
}

const severities: Partial<Record<Consequence['code'], AlertProps['severity']>> = {
  data_loss: 'error',
  manual_edits_overwritten: 'warning',
  tls_protocol_change: 'warning',
  downtime_single_replica: 'warning',
};

/** What a change request brings about. Whoever approves it has not seen the form. */
export function ChangeConsequences({ change: { consequences } }: ChangeConsequencesProps) {
  return consequences.length === 0 ? null : (
    <Stack sx={{ gap: 1 }}>
      {consequences.map(({ code, message }) => (
        <Alert key={code} severity={severities[code] ?? 'info'}>
          {message}
        </Alert>
      ))}
    </Stack>
  );
}
