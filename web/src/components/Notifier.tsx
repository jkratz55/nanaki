import { useMemo, useState, type ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Snackbar from '@mui/material/Snackbar';
import { errorMessage } from '@/lib/errorMessage';
import { NotifyContext, type Notify } from './useNotify';

const visibleMs = 6_000;

interface Notification {
  id: number;
  severity: 'success' | 'error';
  message: string;
}

interface NotifierProps {
  children: ReactNode;
}

/** Shows the messages of useNotify, one after the other. */
export function Notifier({ children }: NotifierProps) {
  const [queue, setQueue] = useState<readonly Notification[]>([]);
  const notify = useMemo<Notify>(() => {
    const add = (severity: Notification['severity'], message: string) => {
      setQueue((waiting) => [...waiting, { id: (waiting.at(-1)?.id ?? 0) + 1, severity, message }]);
    };
    return {
      success: (message) => {
        add('success', message);
      },
      error: (message) => {
        add('error', message);
      },
      failure: (error) => {
        add('error', errorMessage(error));
      },
    };
  }, []);
  const current = queue[0];
  const next = () => {
    setQueue(([, ...waiting]) => waiting);
  };
  return (
    <NotifyContext value={notify}>
      {children}
      {/* Always there, because screen readers announce only what appears within it. */}
      <div aria-live="polite">
        {current !== undefined && (
          <Snackbar
            key={current.id}
            open
            autoHideDuration={visibleMs}
            anchorOrigin={{ vertical: 'bottom', horizontal: 'center' }}
            onClose={(_, reason) => {
              if (reason !== 'clickaway') {
                next();
              }
            }}
          >
            <Alert severity={current.severity} variant="filled" role={undefined} onClose={next}>
              {current.message}
            </Alert>
          </Snackbar>
        )}
      </div>
    </NotifyContext>
  );
}
