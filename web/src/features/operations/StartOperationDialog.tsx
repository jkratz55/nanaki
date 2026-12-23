import type { ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import type { CreateOperationRequest, InstanceDetail, Operation } from '@/api/generated';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { TypedConfirmDialog } from '@/components/TypedConfirmDialog';
import { errorMessage } from '@/lib/errorMessage';
import { useStartOperation } from './hooks/useStartOperation';

/** What the dialogs for all operations have in common. */
export interface StartDialogProps {
  instance: InstanceDetail;
  isOpen: boolean;
  onClose: () => void;
  /** Called with the new operation, after `onClose`. */
  onStarted: (operation: Operation) => void;
}

interface StartStartDialogProps extends StartDialogProps {
  request: Omit<CreateOperationRequest, 'confirmName'>;
  title: string;
  /** What the button says. */
  action: string;
  /** Whether the user has to type the name of the instance. The Portal insists on it, too. */
  isNameNeeded: boolean;
  isDestructive?: boolean;
  children: ReactNode;
}

/** Explains an operation and starts it if the user agrees. */
export function StartOperationDialog({
  instance,
  isOpen,
  onClose,
  onStarted,
  request,
  title,
  action,
  isNameNeeded,
  isDestructive = false,
  children,
}: StartStartDialogProps) {
  const { id, name } = instance;
  const start = useStartOperation(id);
  const close = () => {
    start.reset();
    onClose();
  };
  const dialog = {
    isOpen,
    title,
    action,
    isDestructive,
    isPending: start.isPending,
    onClose: close,
    onConfirm: () => {
      start.mutate(isNameNeeded ? { ...request, confirmName: name } : request, {
        onSuccess: (operation) => {
          close();
          onStarted(operation);
        },
      });
    },
    children: (
      <Stack sx={{ gap: 2 }}>
        {children}
        {start.error !== null && <Alert severity="error">{errorMessage(start.error)}</Alert>}
      </Stack>
    ),
  };
  return isNameNeeded ? (
    <TypedConfirmDialog {...dialog} name={name} />
  ) : (
    <ConfirmDialog {...dialog} />
  );
}
