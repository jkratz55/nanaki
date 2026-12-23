import Button from '@mui/material/Button';
import Typography from '@mui/material/Typography';
import { useMutation } from '@tanstack/react-query';
import { resolveIndexerWarning, type IndexerWarning } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { DetailCard } from '@/components/DetailCard';
import { PlainTable } from '@/components/PlainTable';
import { RelativeTime } from '@/components/RelativeTime';
import { useAfterChange } from '@/components/useAfterChange';
import { useNotify } from '@/components/useNotify';

interface WarningsCardProps {
  warnings: readonly IndexerWarning[];
}

/** Files in the repository that the Portal could not make sense of. */
export function WarningsCard({ warnings }: WarningsCardProps) {
  const notify = useNotify();
  const afterChange = useAfterChange();
  const resolution = useMutation({
    mutationFn: (id: string) => resolveIndexerWarning({ path: { id } }),
    onSuccess: () => {
      afterChange('Resolved the warning', [queryKeys.admin.fleetRepo]);
    },
    onError: notify.failure,
  });
  return (
    <DetailCard title="Warnings">
      {warnings.length === 0 ? (
        <Typography variant="body2" color="textSecondary">
          Every file is in order.
        </Typography>
      ) : (
        <>
          <Typography variant="body2" color="textSecondary" sx={{ mb: 2 }}>
            Correct the file, or resolve the warning to dismiss it. It comes back if the file is
            read again and still is not in order.
          </Typography>
          <PlainTable
            label="Warnings"
            rows={warnings}
            keyOf={({ id }) => id}
            columns={[
              { header: 'File', render: ({ path }) => path },
              { header: 'Problem', render: ({ message }) => message },
              { header: 'Commit', render: ({ commit }) => commit.slice(0, 10) },
              { header: 'Found', render: ({ createdAt }) => <RelativeTime at={createdAt} /> },
              {
                header: 'Actions',
                render: ({ id, path }) => (
                  <Button
                    size="small"
                    aria-label={`Resolve: ${path}`}
                    loading={resolution.isPending && resolution.variables === id}
                    onClick={() => {
                      resolution.mutate(id);
                    }}
                  >
                    Resolve
                  </Button>
                ),
              },
            ]}
          />
        </>
      )}
    </DetailCard>
  );
}
