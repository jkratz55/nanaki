import { useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { useNavigate } from 'react-router';
import type { ChangeRequest } from '@/api/generated';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { useNotify } from '@/components/useNotify';
import { errorMessage } from '@/lib/errorMessage';
import { ChangeConsequences } from './ChangeConsequences';
import { changeActions, type ChangeAction } from './changeActions';
import { useChangeAction } from './hooks/useChangeAction';

interface ApprovalActionsProps {
  change: ChangeRequest;
  /** What to offer, as far as the user is allowed to do it. */
  actions?: readonly ChangeAction[];
}

const all: readonly ChangeAction[] = ['approve', 'reject', 'cancel', 'retry'];
const maxCommentLength = 500;

/** What the user can do with a change request. Each action asks before it does something. */
export function ApprovalActions({ change, actions = all }: ApprovalActionsProps) {
  const notify = useNotify();
  const navigate = useNavigate();
  // The dialog keeps its texts while it disappears.
  const [action, setAction] = useState<ChangeAction>('approve');
  const [isOpen, setIsOpen] = useState(false);
  const [comment, setComment] = useState('');
  const mutation = useChangeAction(change.id, (result) => {
    setIsOpen(false);
    notify.success(changeActions[action].done);
    if (result.id !== change.id) {
      void navigate(`/changes/${result.id}`);
    }
  });
  const texts = changeActions[action];
  const isDeletion = action === 'approve' && change.type === 'delete';
  return (
    <>
      {actions
        .filter((each) => change.permissions[each])
        .map((each) => (
          <Button
            key={each}
            size="small"
            variant={each === 'approve' ? 'contained' : 'outlined'}
            color={changeActions[each].isDestructive ? 'error' : 'primary'}
            onClick={() => {
              setAction(each);
              setComment('');
              mutation.reset();
              setIsOpen(true);
            }}
          >
            {changeActions[each].label}
          </Button>
        ))}
      <ConfirmDialog
        isOpen={isOpen}
        title={texts.title}
        action={texts.confirm}
        isDestructive={
          texts.isDestructive ||
          isDeletion ||
          (action === 'approve' && change.consequences.some(({ code }) => code === 'data_loss'))
        }
        isPending={mutation.isPending}
        isDisabled={texts.comment === 'required' && comment.trim() === ''}
        onConfirm={() => {
          mutation.mutate({ action, comment });
        }}
        onClose={() => {
          setIsOpen(false);
        }}
      >
        <Stack sx={{ gap: 2 }}>
          <div>{texts.text}</div>
          {isDeletion && (
            <Alert severity="error">
              {`${change.instance.name} will be deleted, with all its data and volumes. This cannot be undone.`}
            </Alert>
          )}
          {action === 'approve' && <ChangeConsequences change={change} />}
          {texts.comment !== 'none' && (
            <TextField
              label={texts.comment === 'required' ? 'Comment' : 'Comment (optional)'}
              value={comment}
              onChange={(event) => {
                setComment(event.target.value);
              }}
              required={texts.comment === 'required'}
              autoFocus
              multiline
              fullWidth
              slotProps={{ htmlInput: { maxLength: maxCommentLength } }}
            />
          )}
          {mutation.error !== null && (
            <Alert severity="error">{errorMessage(mutation.error)}</Alert>
          )}
        </Stack>
      </ConfirmDialog>
    </>
  );
}
