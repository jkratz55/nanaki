import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { QueryBoundary } from '@/components/QueryBoundary';
import { RelativeTime } from '@/components/RelativeTime';
import { useOperation } from '../hooks/useOperation';
import { OperationProgress } from '../OperationProgress';
import { DiagnosticView } from './DiagnosticView';

interface DiagnosticOutcomeProps {
  operationId: string;
  /** The instance that the page is about. */
  instanceId: string;
}

/** Shows how far a diagnostic is, and then what it has found. */
export function DiagnosticOutcome({ operationId, instanceId }: DiagnosticOutcomeProps) {
  return (
    <QueryBoundary query={useOperation(operationId)} skeleton={<Skeleton variant="rounded" />}>
      {(operation) => {
        const { result, params } = operation;
        if (operation.instanceId !== instanceId) {
          return <Typography variant="body2">This result is about another instance.</Typography>;
        }
        if (result === null || !('data' in result)) {
          return <OperationProgress operation={operation} />;
        }
        return (
          <Stack component="section" aria-label="Result" sx={{ gap: 2 }}>
            <Typography variant="caption" color="textSecondary">
              {'Collected '}
              <RelativeTime at={result.collectedAt} />
              {result.pod !== null && result.pod !== '' && ` from ${result.pod}`}
            </Typography>
            <DiagnosticView result={result} event={params.event ?? null} />
          </Stack>
        );
      }}
    </QueryBoundary>
  );
}
