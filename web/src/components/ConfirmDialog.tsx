import { useId, type ReactNode } from 'react';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';

export interface ConfirmDialogProps {
  isOpen: boolean;
  /** Such as "Cancel this change?". */
  title: string;
  /** What happens if the user agrees. */
  children: ReactNode;
  /** What the button says, such as "Cancel change". */
  action: string;
  /** Whether something is lost. */
  isDestructive?: boolean;
  /** Whether what was confirmed is being done. The dialog cannot be closed meanwhile. */
  isPending?: boolean;
  /** Whether something is still missing. */
  isDisabled?: boolean;
  onConfirm: () => void;
  onClose: () => void;
  /** Called when the dialog has disappeared. */
  onExited?: () => void;
}

/** Asks before something is done. */
export function ConfirmDialog({
  isOpen,
  title,
  children,
  action,
  isDestructive = false,
  isPending = false,
  isDisabled = false,
  onConfirm,
  onClose,
  onExited,
}: ConfirmDialogProps) {
  const id = useId();
  return (
    <Dialog
      open={isOpen}
      onClose={() => {
        if (!isPending) {
          onClose();
        }
      }}
      aria-labelledby={`${id}-title`}
      aria-describedby={`${id}-text`}
      slotProps={{ transition: { ...(onExited !== undefined && { onExited }) } }}
    >
      <form
        onSubmit={(event) => {
          // Does not happen while the button is disabled, not even with the Enter key.
          event.preventDefault();
          onConfirm();
        }}
      >
        <DialogTitle id={`${id}-title`}>{title}</DialogTitle>
        <DialogContent id={`${id}-text`}>{children}</DialogContent>
        <DialogActions>
          <Button onClick={onClose} disabled={isPending}>
            Back
          </Button>
          <Button
            type="submit"
            variant="contained"
            color={isDestructive ? 'error' : 'primary'}
            disabled={isDisabled}
            loading={isPending}
          >
            {action}
          </Button>
        </DialogActions>
      </form>
    </Dialog>
  );
}
