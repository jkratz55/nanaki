import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useOperation } from './hooks/useOperation';
import { isFinished } from './isFinished';
import { OperationProgress } from './OperationProgress';

interface OperationFollowerProps {
  operationId: string;
}

/** Follows an operation that changes an instance until it has ended. */
export function OperationFollower({ operationId }: OperationFollowerProps) {
  return (
    <QueryBoundary query={useOperation(operationId)} skeleton={<Skeleton variant="rounded" />}>
      {(operation) => (
        <>
          <OperationProgress operation={operation} />
          {!isFinished(operation) && (
            <Typography variant="body2" color="textSecondary" sx={{ mt: 2 }}>
              It goes on if you close this window.
            </Typography>
          )}
        </>
      )}
    </QueryBoundary>
  );
}
