import Alert from '@mui/material/Alert';
import { restartConsequences } from './restartConsequences';
import { StartOperationDialog, type StartDialogProps } from './StartOperationDialog';

/** Replaces the pods of an instance, once the user knows what that means. */
export function RestartDialog(props: StartDialogProps) {
  const { name, environment } = props.instance;
  const { text, isDataLost } = restartConsequences(props.instance);
  return (
    <StartOperationDialog
      {...props}
      request={{ kind: 'restart' }}
      title={`Restart ${name}?`}
      action="Restart"
      isNameNeeded={environment?.production ?? false}
      isDestructive={isDataLost}
    >
      <div>{text}</div>
      {isDataLost && (
        <Alert severity="error">
          All data will be lost, because this instance has no volume for snapshots.
        </Alert>
      )}
    </StartOperationDialog>
  );
}
