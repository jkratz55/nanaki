import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { deleteInstance, type InstanceDetail, type MergePolicy } from '@/api/generated';
import { useEnvironments } from '@/api/hooks/useEnvironments';
import { queryKeys } from '@/api/queryKeys';
import { TypedConfirmDialog } from '@/components/TypedConfirmDialog';
import { useNotify } from '@/components/useNotify';
import { errorMessage } from '@/lib/errorMessage';

interface DeleteInstanceDialogProps {
  instance: InstanceDetail;
  isOpen: boolean;
  onClose: () => void;
}

const maxReasonLength = 500;

const approvals: Record<MergePolicy, string> = {
  auto: 'This happens at once, without an approval. ',
  approval: 'Somebody has to approve the deletion before it happens. ',
};

/** Deletes an instance with its data, once the user has typed its name. */
export function DeleteInstanceDialog({ instance, isOpen, onClose }: DeleteInstanceDialogProps) {
  const { id, name, environment } = instance;
  const [reason, setReason] = useState('');
  const notify = useNotify();
  const queryClient = useQueryClient();
  const policy = useEnvironments().data?.items.find(
    (each) => each.id === environment?.id,
  )?.mergePolicy;
  const deletion = useMutation({
    mutationFn: () => {
      const text = reason.trim();
      const body = { confirmName: name, ...(text !== '' && { reason: text }) };
      return deleteInstance({ path: { id }, body });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.all });
      void queryClient.invalidateQueries({ queryKey: queryKeys.changes.lists });
      notify.success(`The deletion of ${name} is on its way`);
      close();
    },
  });
  const close = () => {
    setReason('');
    deletion.reset();
    onClose();
  };
  return (
    <TypedConfirmDialog
      isOpen={isOpen}
      title={`Delete ${name}?`}
      name={name}
      action="Delete instance"
      isPending={deletion.isPending}
      onConfirm={() => {
        deletion.mutate();
      }}
      onClose={close}
    >
      <Stack sx={{ gap: 2 }}>
        <Alert severity="error">
          All data of this instance and its volumes will be destroyed. This cannot be undone.
        </Alert>
        <div>
          {/* Better nothing than something wrong as long as it is unknown. */}
          {policy !== undefined && approvals[policy]}
          Afterwards, the name can be used again.
        </div>
        <TextField
          label="Reason (optional)"
          helperText="Shown to reviewers"
          value={reason}
          onChange={(event) => {
            setReason(event.target.value);
          }}
          multiline
          fullWidth
          slotProps={{ htmlInput: { maxLength: maxReasonLength } }}
        />
        {deletion.error !== null && <Alert severity="error">{errorMessage(deletion.error)}</Alert>}
      </Stack>
    </TypedConfirmDialog>
  );
}
