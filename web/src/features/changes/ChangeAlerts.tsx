import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import type { ChangeRequest } from '@/api/generated';

interface ChangeAlertsProps {
  change: ChangeRequest;
}

const pending = {
  cancel: 'This change is being cancelled.',
  reject: 'This change is being rejected.',
};

/** Points out what keeps a change from being applied. */
export function ChangeAlerts({ change }: ChangeAlertsProps) {
  const { error, mergeBlockedReason, applyDelayed, pendingAction, status, approval } = change;
  const isBeingMerged = status === 'awaiting_approval' && approval !== null;
  return (
    <Stack sx={{ gap: 1, mb: 2, '&:empty': { display: 'none' } }}>
      {error !== null && <Alert severity="error">{error}</Alert>}
      {mergeBlockedReason !== null && (
        <Alert severity="warning">{`The pull request cannot be merged: ${mergeBlockedReason}`}</Alert>
      )}
      {applyDelayed && (
        <Alert severity="warning">
          The change was merged a while ago but has not arrived in the cluster. Argo CD may be
          behind or unable to apply it.
        </Alert>
      )}
      {pendingAction !== null && <Alert severity="info">{pending[pendingAction]}</Alert>}
      {isBeingMerged && pendingAction === null && mergeBlockedReason === null && (
        <Alert severity="info">Approved. The pull request is being merged.</Alert>
      )}
    </Stack>
  );
}
