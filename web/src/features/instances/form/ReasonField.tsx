import { useId } from 'react';
import TextField from '@mui/material/TextField';
import { useInstanceField } from './useInstanceField';

/** Why the user wants this. */
export function ReasonField() {
  const id = useId();
  const { field, error } = useInstanceField('reason');
  const { ref, ...input } = field;
  return (
    <TextField
      {...input}
      inputRef={ref}
      id={id}
      label="Reason (optional)"
      multiline
      minRows={2}
      fullWidth
      error={error !== undefined}
      helperText={error ?? 'Shown to reviewers'}
    />
  );
}
