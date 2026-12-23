import Delete from '@mui/icons-material/DeleteOutlined';
import Edit from '@mui/icons-material/Edit';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Grid from '@mui/material/Grid';
import Stack from '@mui/material/Stack';
import type { Cluster } from '@/api/generated';
import { PageHeader } from '@/components/PageHeader';
import { StatusChip } from '@/components/StatusChip';
import { useDialog } from '@/lib/useDialog';
import { AgentCard } from './AgentCard';
import { ClusterCard } from './ClusterCard';
import { ClusterDialog } from './ClusterDialog';
import { connectionStatus } from './connectionStatus';
import { DeleteClusterDialog } from './DeleteClusterDialog';
import { TokensCard } from './TokensCard';

interface ClusterViewProps {
  cluster: Cluster;
}

/** Everything about a cluster. */
export function ClusterView({ cluster }: ClusterViewProps) {
  const editing = useDialog();
  const deleting = useDialog();
  const { displayName, warnings, environment, instanceCounts } = cluster;
  const isUsed = environment !== null || instanceCounts.managed > 0;
  const half = { xs: 12, md: 6 };
  return (
    <>
      <PageHeader
        title={displayName}
        breadcrumbs={[{ label: 'Clusters', to: '/admin/clusters' }]}
        actions={
          <>
            <Button
              variant="outlined"
              startIcon={<Edit />}
              onClick={() => {
                editing.open();
              }}
            >
              Edit
            </Button>
            {/* The Portal refuses to delete a cluster that is in use. */}
            {!isUsed && (
              <Button
                variant="outlined"
                color="error"
                startIcon={<Delete />}
                onClick={() => {
                  deleting.open();
                }}
              >
                Delete
              </Button>
            )}
          </>
        }
      >
        <StatusChip status={connectionStatus(cluster)} />
      </PageHeader>
      <Stack sx={{ gap: 2 }}>
        {warnings.map(({ message }) => (
          <Alert key={message} severity="warning">
            {message}
          </Alert>
        ))}
        <Grid container spacing={2}>
          <Grid size={half}>
            <ClusterCard cluster={cluster} />
          </Grid>
          <Grid size={half}>
            <AgentCard cluster={cluster} />
          </Grid>
        </Grid>
        <TokensCard cluster={cluster} />
      </Stack>
      <ClusterDialog cluster={cluster} isOpen={editing.isOpen} onClose={editing.close} />
      <DeleteClusterDialog cluster={cluster} isOpen={deleting.isOpen} onClose={deleting.close} />
    </>
  );
}
