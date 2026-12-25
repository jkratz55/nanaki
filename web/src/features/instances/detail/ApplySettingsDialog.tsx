import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { updateInstance, type InstanceDetail } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { useNotify } from '@/components/useNotify';
import { restartConsequences } from '@/features/operations';
import { errorMessage } from '@/lib/errorMessage';

interface ApplySettingsDialogProps {
  instance: InstanceDetail;
  isOpen: boolean;
  onClose: () => void;
}

/**
 * Writes the manifests of an instance anew, so that it gets the current settings of its
 * environment without any other change.
 */
export function ApplySettingsDialog({ instance, isOpen, onClose }: ApplySettingsDialogProps) {
  const { id, name, environment, desiredSpecEtag, manifestDrift } = instance;
  // As with a restart, because the pods may have to be replaced.
  const { isDataLost } = restartConsequences(instance);
  const notify = useNotify();
  const queryClient = useQueryClient();
  const application = useMutation({
    mutationFn: () =>
      updateInstance({
        path: { id },
        body: {
          renderAgain: true,
          ...(manifestDrift && { overwriteManualEdits: true }),
          ...(isDataLost && { acknowledgeDataLoss: true }),
        },
        ...(desiredSpecEtag !== null && { headers: { 'If-Match': desiredSpecEtag } }),
      }),
    onSuccess: ({ instance: updated }) => {
      queryClient.setQueryData(queryKeys.instances.detail(id), updated);
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.all });
      void queryClient.invalidateQueries({ queryKey: queryKeys.changes.lists });
      notify.success(`The settings are on their way to ${name}`);
      close();
    },
  });
  const close = () => {
    application.reset();
    onClose();
  };
  return (
    <ConfirmDialog
      isOpen={isOpen}
      title={`Apply environment settings to ${name}?`}
      action="Apply settings"
      isDestructive={isDataLost}
      isPending={application.isPending}
      onConfirm={() => {
        application.mutate();
      }}
      onClose={close}
    >
      <Stack sx={{ gap: 2 }}>
        <div>
          {`Settings of ${environment?.name ?? 'the environment'} that were changed after the last change of this instance take effect. The instance itself stays as it was requested.`}
        </div>
        <Alert severity="warning">
          Depending on what has changed in the settings, pods are replaced one at a time.
        </Alert>
        {isDataLost && (
          <Alert severity="error">
            All data of the instance will be lost if its pod is replaced: only the memory of its one
            pod has it, and there are no snapshots.
          </Alert>
        )}
        {manifestDrift && (
          <Alert severity="warning">
            What was edited in the fleet repository by hand will be overwritten.
          </Alert>
        )}
        {application.error !== null && (
          <Alert severity="error">{errorMessage(application.error)}</Alert>
        )}
      </Stack>
    </ConfirmDialog>
  );
}
