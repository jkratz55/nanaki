import ErrorOutlined from '@mui/icons-material/ErrorOutlined';
import Button from '@mui/material/Button';
import { errorMessage } from '@/lib/errorMessage';
import { EmptyState } from './EmptyState';

interface ErrorStateProps {
  /** What went wrong, if that is known. */
  error?: Error | undefined;
  onRetry: () => void;
}

/** Shown where something could not be loaded. */
export function ErrorState({ error, onRetry }: ErrorStateProps) {
  return (
    <div role="alert">
      <EmptyState
        icon={<ErrorOutlined />}
        title="This could not be loaded"
        description={errorMessage(error)}
        action={
          <Button variant="outlined" onClick={onRetry}>
            Try again
          </Button>
        }
      />
    </div>
  );
}
