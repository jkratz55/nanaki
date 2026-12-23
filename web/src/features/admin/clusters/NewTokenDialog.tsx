import { useId, useState } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { CodeBlock } from '@/components/CodeBlock';
import { CopyField } from '@/components/CopyField';

interface NewTokenDialogProps {
  token: string;
  onClose: () => void;
}

/** Shows a new token, which nobody can see again. The user has to say that they have it. */
export function NewTokenDialog({ token, onClose }: NewTokenDialogProps) {
  const id = useId();
  const [isStored, setIsStored] = useState(false);
  return (
    // Neither a click next to it nor the Escape key closes it: the token would be lost.
    <Dialog open maxWidth="md" aria-labelledby={id}>
      <DialogTitle id={id}>The new token</DialogTitle>
      <DialogContent dividers>
        <Stack sx={{ gap: 2 }}>
          <Alert severity="warning">
            This is the only time that the token is shown. Whoever has it can act as the Agent of
            this cluster.
          </Alert>
          <CopyField label="Token" value={token} />
          <Typography variant="body2">
            Store it in the cluster, where the Agent expects it, with this command:
          </Typography>
          <CodeBlock
            label="command"
            code={`kubectl -n nanaki-system create secret generic nanaki-agent-token --from-literal=token=${token}`}
            isProse
          />
          <FormControlLabel
            label="I have stored this token"
            control={
              <Checkbox
                checked={isStored}
                onChange={(_, isChecked) => {
                  setIsStored(isChecked);
                }}
              />
            }
          />
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button variant="contained" disabled={!isStored} onClick={onClose}>
          Close
        </Button>
      </DialogActions>
    </Dialog>
  );
}
