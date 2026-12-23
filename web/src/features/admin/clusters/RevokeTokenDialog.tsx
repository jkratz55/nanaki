import { revokeClusterToken, type Cluster, type ClusterToken } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ConfirmRequestDialog } from '@/components/ConfirmRequestDialog';
import { useAfterChange } from '@/components/useAfterChange';

interface RevokeTokenDialogProps {
  cluster: Cluster;
  token: ClusterToken;
  isOpen: boolean;
  onClose: () => void;
}

/** Makes a token useless, once the user has agreed. */
export function RevokeTokenDialog({ cluster, token, isOpen, onClose }: RevokeTokenDialogProps) {
  const afterChange = useAfterChange();
  return (
    <ConfirmRequestDialog
      isOpen={isOpen}
      onClose={onClose}
      title="Revoke this token?"
      action="Revoke token"
      isDestructive
      send={() => revokeClusterToken({ path: { id: cluster.id, tokenId: token.id } })}
      onDone={() => {
        afterChange('Revoked the token', [queryKeys.clusters.tokens(cluster.id)]);
      }}
    >
      An Agent that uses “{token.description}” is disconnected at once and cannot come back with it.
      This cannot be undone.
    </ConfirmRequestDialog>
  );
}
