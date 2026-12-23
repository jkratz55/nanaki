import Alert from '@mui/material/Alert';
import type { Engine } from '@/api/generated';
import { StartOperationDialog, type StartDialogProps } from './StartOperationDialog';

const explanations: Record<Engine, string[]> = {
  redis: [
    'For a while, both the new and the previous password work, so that clients can change over. Then the pods are replaced one at a time, and the previous password stops working.',
    'A pod that restarts in the meantime may refuse the previous password for a short time.',
  ],
  dragonfly: [
    'New connections need the new password at once: the previous one stops working for them. Connections that are already open stay open.',
  ],
};

/** Replaces the password of an instance, once its name is typed. */
export function RotateDialog(props: StartDialogProps) {
  const { name, engine, rollout, credentials, connection } = props.instance;
  const { keyVault } = connection;
  return (
    <StartOperationDialog
      {...props}
      request={{ kind: 'rotate_credentials' }}
      title={`Rotate the password of ${name}?`}
      action="Rotate password"
      isNameNeeded
      isDestructive
    >
      <div>Nanaki generates a new password. Afterwards, you can reveal it on the overview.</div>
      {explanations[engine].map((text) => (
        <div key={text}>{text}</div>
      ))}
      {keyVault.configured && (
        <div>
          {'Azure Key Vault gets the new password as '}
          <code>{keyVault.secretName}</code>.
        </div>
      )}
      {rollout.inProgress && (
        <Alert severity="info">
          Pods are being replaced at the moment. The rotation starts when that has finished.
        </Alert>
      )}
      {credentials.rotationPhase !== '' && (
        <Alert severity="info">
          An earlier rotation has not finished yet. This one starts afterwards.
        </Alert>
      )}
    </StartOperationDialog>
  );
}
