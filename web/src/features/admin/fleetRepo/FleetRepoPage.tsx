import Sync from '@mui/icons-material/Sync';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import { useMutation } from '@tanstack/react-query';
import { reindexFleetRepository } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { LoadingPage } from '@/components/LoadingPage';
import { PageHeader } from '@/components/PageHeader';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useAfterChange } from '@/components/useAfterChange';
import { useNotify } from '@/components/useNotify';
import { RepositoryCard } from './RepositoryCard';
import { useGitOpsStatus } from './useGitOpsStatus';
import { WarningsCard } from './WarningsCard';

/** Shows how the Portal and the fleet repository get along (SPEC §15.7.6). */
export default function FleetRepoPage() {
  const status = useGitOpsStatus();
  const notify = useNotify();
  const afterChange = useAfterChange();
  const reindex = useMutation({
    mutationFn: () => reindexFleetRepository(),
    onSuccess: () => {
      afterChange('The Portal is about to read the whole repository', [queryKeys.admin.fleetRepo]);
    },
    onError: notify.failure,
  });
  return (
    <>
      <PageHeader
        title="Fleet repository"
        actions={
          <Button
            variant="outlined"
            startIcon={<Sync />}
            loading={reindex.isPending}
            loadingPosition="start"
            onClick={() => {
              reindex.mutate();
            }}
          >
            Re-index now
          </Button>
        }
      />
      <QueryBoundary query={status} skeleton={<LoadingPage />}>
        {(loaded) => (
          <Stack sx={{ gap: 2 }}>
            <RepositoryCard status={loaded} />
            <WarningsCard warnings={loaded.warnings} />
          </Stack>
        )}
      </QueryBoundary>
    </>
  );
}
