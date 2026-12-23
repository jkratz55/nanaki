import type { ReactNode } from 'react';
import CssBaseline from '@mui/material/CssBaseline';
import { ThemeProvider } from '@mui/material/styles';
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { Notifier } from '@/components/Notifier';
import { ErrorBoundary } from './errors/ErrorBoundary';
import { theme } from './theme/theme';

interface AppProps {
  queryClient: QueryClient;
  /** The router. */
  children: ReactNode;
}

/** What every page needs: the design, the query cache and notifications. */
export function App({ queryClient, children }: AppProps) {
  return (
    <ThemeProvider theme={theme} defaultMode="system" disableTransitionOnChange>
      <CssBaseline enableColorScheme />
      <ErrorBoundary>
        <QueryClientProvider client={queryClient}>
          <Notifier>{children}</Notifier>
        </QueryClientProvider>
      </ErrorBoundary>
    </ThemeProvider>
  );
}
