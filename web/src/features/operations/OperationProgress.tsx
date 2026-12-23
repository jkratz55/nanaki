import Alert from '@mui/material/Alert';
import AlertTitle from '@mui/material/AlertTitle';
import Box from '@mui/material/Box';
import LinearProgress from '@mui/material/LinearProgress';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { Operation } from '@/api/generated';
import { StatusChip } from '@/components/StatusChip';
import { formatDateTime } from '@/lib/time';
import { describeResult } from './describeResult';
import { ElapsedTime } from './ElapsedTime';
import { isFinished } from './isFinished';

interface OperationProgressProps {
  operation: Operation;
}

/** How far an operation is, and in the end what it has done or why it has failed. */
export function OperationProgress({ operation }: OperationProgressProps) {
  const { status, createdAt, finishedAt, progress, result, errorCode, errorMessage } = operation;
  return (
    <Stack sx={{ gap: 2 }}>
      <Stack direction="row" role="status" sx={{ alignItems: 'center', gap: 1.5 }}>
        <StatusChip status={status} />
        {/* Not part of the live region, which would be read out every second. */}
        <Typography component="span" variant="body2" color="textSecondary" aria-live="off">
          <ElapsedTime from={createdAt} to={finishedAt} />
        </Typography>
      </Stack>
      {!isFinished(operation) && <LinearProgress aria-label="In progress" />}
      {progress.length > 0 && (
        <Box
          component="ol"
          aria-label="Progress"
          sx={{ listStyle: 'none', m: 0, p: 0, maxHeight: '30vh', overflow: 'auto' }}
        >
          {progress.map(({ at, message }, index) => (
            <Stack
              key={`${index}-${at}`}
              component="li"
              direction="row"
              sx={{ gap: 1.5, typography: 'body2' }}
            >
              <Box
                component="time"
                dateTime={at}
                title={formatDateTime(at)}
                sx={{ color: 'text.secondary', whiteSpace: 'nowrap' }}
              >
                <ElapsedTime from={createdAt} to={at} />
              </Box>
              <span>{message}</span>
            </Stack>
          ))}
        </Box>
      )}
      {status === 'succeeded' && <Alert severity="success">{describeResult(result)}</Alert>}
      {(status === 'failed' || status === 'timed_out') && (
        <Alert severity="error">
          <AlertTitle>{status === 'failed' ? 'It has failed' : 'It took too long'}</AlertTitle>
          {errorMessage ?? 'Nothing more is known.'}
          {errorCode !== null && (
            <Typography variant="caption" component="p" sx={{ mt: 0.5 }}>
              Code: <code>{errorCode}</code>
            </Typography>
          )}
        </Alert>
      )}
    </Stack>
  );
}
