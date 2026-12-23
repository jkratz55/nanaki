import { useState } from 'react';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { ConfirmDialog, type ConfirmDialogProps } from './ConfirmDialog';

interface TypedConfirmDialogProps extends Omit<
  ConfirmDialogProps,
  'isDestructive' | 'isDisabled' | 'onExited'
> {
  /** What the user has to type: the name of what is about to be lost. */
  name: string;
}

/** Asks before something irreversible is done. The user has to type its name. */
export function TypedConfirmDialog({ name, children, ...dialog }: TypedConfirmDialogProps) {
  const [typed, setTyped] = useState('');
  return (
    <ConfirmDialog
      {...dialog}
      isDestructive
      isDisabled={typed !== name}
      onExited={() => {
        setTyped('');
      }}
    >
      <Stack sx={{ gap: 2 }}>
        <div>{children}</div>
        <TextField
          label={`Type ${name} to confirm`}
          value={typed}
          onChange={(event) => {
            setTyped(event.target.value);
          }}
          autoFocus
          fullWidth
          slotProps={{
            htmlInput: { autoComplete: 'off', autoCapitalize: 'off', spellCheck: false },
          }}
        />
      </Stack>
    </ConfirmDialog>
  );
}
