import { useNavigate } from 'react-router';
import { deleteCluster, type Cluster } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ConfirmRequestDialog } from '@/components/ConfirmRequestDialog';
import { useAfterChange } from '@/components/useAfterChange';

interface DeleteClusterDialogProps {
  cluster: Cluster;
  isOpen: boolean;
  onClose: () => void;
}

/** Makes Nanaki forget a cluster, once the user has typed its name. */
export function DeleteClusterDialog({ cluster, isOpen, onClose }: DeleteClusterDialogProps) {
  const { id, name, displayName } = cluster;
  const navigate = useNavigate();
  const afterChange = useAfterChange();
  return (
    <ConfirmRequestDialog
      isOpen={isOpen}
      onClose={onClose}
      title={`Delete ${displayName}?`}
      action="Delete cluster"
      isDestructive
      typedName={name}
      send={() => deleteCluster({ path: { id } })}
      onDone={() => {
        // First, because this page no longer exists.
        void navigate('/admin/clusters');
        afterChange(`Deleted the cluster ${displayName}`, [
          queryKeys.clusters.lists,
          queryKeys.instances.all,
        ]);
      }}
    >
      Nanaki forgets the cluster and everything that it has found there. Its tokens stop working.
      Nothing happens to the cluster itself.
    </ConfirmRequestDialog>
  );
}
