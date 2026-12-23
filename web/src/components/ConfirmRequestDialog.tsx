import type { ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import { useMutation } from '@tanstack/react-query';
import { errorMessage } from '@/lib/errorMessage';
import { ConfirmDialog } from './ConfirmDialog';
import { TypedConfirmDialog } from './TypedConfirmDialog';

interface ConfirmRequestDialogProps {
  isOpen: boolean;
  /** Such as "Revoke this token?". */
  title: string;
  /** What happens if the user agrees. */
  children: ReactNode;
  /** What the button says, such as "Revoke token". */
  action: string;
  isDestructive?: boolean;
  /** What the user has to type first, if the consequences are serious. */
  typedName?: string;
  send: () => Promise<unknown>;
  /** Called before the dialog closes. */
  onDone: () => void;
  onClose: () => void;
}

/** Asks before a request is sent, and stays open to say why if it fails. */
export function ConfirmRequestDialog({
  children,
  typedName,
  send,
  onDone,
  onClose,
  ...dialog
}: ConfirmRequestDialogProps) {
  const request = useMutation({
    mutationFn: send,
    onSuccess: () => {
      onDone();
      onClose();
    },
  });
  const content = {
    ...dialog,
    isPending: request.isPending,
    onConfirm: () => {
      request.mutate();
    },
    onClose: () => {
      request.reset();
      onClose();
    },
    children: (
      <Stack sx={{ gap: 2 }}>
        <div>{children}</div>
        {request.error !== null && <Alert severity="error">{errorMessage(request.error)}</Alert>}
      </Stack>
    ),
  };
  return typedName === undefined ? (
    <ConfirmDialog {...content} />
  ) : (
    <TypedConfirmDialog {...content} name={typedName} />
  );
}
