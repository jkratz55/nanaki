import { useState } from 'react';
import Alert from '@mui/material/Alert';
import MenuItem from '@mui/material/MenuItem';
import TextField from '@mui/material/TextField';
import { StartOperationDialog, type StartDialogProps } from './StartOperationDialog';

/** How many databases there are, numbered from 0 (SPEC §14.6). */
const databases = 16;
const all = 'all';

/** Removes all keys of an instance or of one of its databases, once its name is typed. */
export function FlushDialog({ onClose, ...props }: StartDialogProps) {
  const [scope, setScope] = useState(all);
  const isAll = scope === all;
  return (
    <StartOperationDialog
      {...props}
      onClose={() => {
        setScope(all);
        onClose();
      }}
      request={{ kind: 'flush', params: isAll ? {} : { db: Number(scope) } }}
      title={`Flush ${props.instance.name}?`}
      action={isAll ? 'Flush all databases' : `Flush database ${scope}`}
      isNameNeeded
      isDestructive
    >
      <Alert severity="error">
        {isAll
          ? 'All keys in all databases will be removed. This cannot be undone.'
          : `All keys in database ${scope} will be removed. This cannot be undone.`}
      </Alert>
      <TextField
        select
        label="What to remove"
        value={scope}
        onChange={(event) => {
          setScope(event.target.value);
        }}
        fullWidth
      >
        <MenuItem value={all}>All databases</MenuItem>
        {Array.from({ length: databases }, (_, db) => (
          <MenuItem key={db} value={String(db)}>{`Database ${db}`}</MenuItem>
        ))}
      </TextField>
    </StartOperationDialog>
  );
}
