import { useId, useState } from 'react';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import type { OperationKind } from '@/api/generated';
import { OperationFollower } from './OperationFollower';
import { operationNames } from './operationNames';

/** Which operation to show. */
export interface WatchedOperation {
  id: string;
  kind: OperationKind;
}

interface OperationDialogProps {
  /** Null closes the dialog. */
  operation: WatchedOperation | null;
  instanceName: string;
  onClose: () => void;
}

/** Shows how an operation goes on. It does so whether or not anybody watches. */
export function OperationDialog({ operation, instanceName, onClose }: OperationDialogProps) {
  const id = useId();
  // While the dialog disappears, it still has its content.
  const [shown, setShown] = useState(operation);
  if (operation !== null && operation !== shown) {
    setShown(operation);
  }
  return (
    <Dialog open={operation !== null} onClose={onClose} aria-labelledby={id}>
      {shown !== null && (
        <>
          <DialogTitle id={id}>{`${operationNames[shown.kind]} of ${instanceName}`}</DialogTitle>
          <DialogContent>
            <OperationFollower key={shown.id} operationId={shown.id} />
          </DialogContent>
        </>
      )}
      <DialogActions>
        <Button onClick={onClose}>Close</Button>
      </DialogActions>
    </Dialog>
  );
}
