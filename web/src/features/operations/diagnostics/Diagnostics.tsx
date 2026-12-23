import { useState } from 'react';
import History from '@mui/icons-material/History';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Grid from '@mui/material/Grid';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useSearchParams } from 'react-router';
import type { DiagnosticKind, InstanceDetail } from '@/api/generated';
import { useCapabilities } from '@/api/hooks/useCapabilities';
import { DetailCard } from '@/components/DetailCard';
import { QueryBoundary } from '@/components/QueryBoundary';
import { parseId } from '@/lib/addressParams';
import { DiagnosticForm } from './DiagnosticForm';
import { diagnosticKinds } from './diagnosticKinds';
import { DiagnosticList } from './DiagnosticList';
import { DiagnosticOutcome } from './DiagnosticOutcome';
import { HistoryDrawer } from './HistoryDrawer';

interface DiagnosticsProps {
  instance: InstanceDetail;
}

/**
 * Looks into an instance. The address names the diagnostic and the operation whose result is
 * shown, so a result can be found again after reloading the page.
 */
export function Diagnostics({ instance }: DiagnosticsProps) {
  const capabilities = useCapabilities();
  const [params, setParams] = useSearchParams();
  const [isHistoryOpen, setIsHistoryOpen] = useState(false);
  // What was shown last for the other diagnostics.
  const [latest, setLatest] = useState<Partial<Record<DiagnosticKind, string>>>({});
  const operationId = parseId(params.get('operation'));

  const show = (kind: DiagnosticKind, id: string | undefined) => {
    setLatest({ ...latest, ...(id !== undefined && { [kind]: id }) });
    setParams(
      (current) => {
        const next = new URLSearchParams(current);
        next.set('diagnostic', kind);
        next.delete('operation');
        if (id !== undefined) {
          next.set('operation', id);
        }
        return next;
      },
      { replace: true, preventScrollReset: true },
    );
  };

  return (
    <QueryBoundary
      query={capabilities}
      skeleton={<Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(40) }} />}
    >
      {({ engines }) => {
        const kinds = engines[instance.engine]?.diagnostics ?? [];
        const kind = kinds.find((each) => each === params.get('diagnostic')) ?? 'info';
        const { label, description } = diagnosticKinds[kind];
        return (
          <Grid container spacing={2}>
            <Grid size={{ xs: 12, md: 3, lg: 2 }}>
              <DiagnosticList
                kinds={kinds}
                selected={kind}
                onSelect={(next) => {
                  if (next !== kind) {
                    show(next, latest[next]);
                  }
                }}
              />
            </Grid>
            <Grid size={{ xs: 12, md: 9, lg: 10 }}>
              <DetailCard title={label}>
                <Stack sx={{ gap: 2 }}>
                  <Stack
                    direction="row"
                    sx={{ justifyContent: 'space-between', alignItems: 'flex-start', gap: 2 }}
                  >
                    <Typography variant="body2" color="textSecondary">
                      {description}
                    </Typography>
                    <Button
                      size="small"
                      startIcon={<History />}
                      onClick={() => {
                        setIsHistoryOpen(true);
                      }}
                    >
                      History
                    </Button>
                  </Stack>
                  {!instance.permissions.operate && (
                    <Alert severity="info">
                      Diagnostics cannot be run in the current state of the instance.
                    </Alert>
                  )}
                  <DiagnosticForm
                    key={kind}
                    instance={instance}
                    kind={kind}
                    onStarted={({ id }) => {
                      show(kind, id);
                    }}
                  />
                  {operationId !== null && (
                    <DiagnosticOutcome
                      key={operationId}
                      operationId={operationId}
                      instanceId={instance.id}
                    />
                  )}
                </Stack>
              </DetailCard>
            </Grid>
            <HistoryDrawer
              instanceId={instance.id}
              isOpen={isHistoryOpen}
              onClose={() => {
                setIsHistoryOpen(false);
              }}
              onSelect={(diagnostic, id) => {
                setIsHistoryOpen(false);
                show(diagnostic, id);
              }}
            />
          </Grid>
        );
      }}
    </QueryBoundary>
  );
}
