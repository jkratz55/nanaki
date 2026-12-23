import type { ReactNode } from 'react';
import { useQuery, type QueryFunctionContext } from '@tanstack/react-query';
import { ApiError } from '@/api/ApiError';
import { setCsrfToken } from '@/api/client';
import { getMe, type Me } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ErrorState } from '@/components/ErrorState';
import { LoadingPage } from '@/components/LoadingPage';
import { reloadPage } from './reloadPage';
import { SessionContext } from './useSession';

interface SessionProviderProps {
  children: ReactNode;
}

/**
 * Finds out who is signed in, and shows its children to them only. Everybody else is sent to
 * the login by the API client.
 */
export function SessionProvider({ children }: SessionProviderProps) {
  const session = useQuery({
    queryKey: queryKeys.session,
    queryFn: fetchSession,
    // Whoever signs in again in another tab gets another CSRF token, which this tab needs too.
    // It is fetched when the user comes back to this tab.
    staleTime: 0,
  });
  if (session.data !== undefined) {
    return <SessionContext value={session.data}>{children}</SessionContext>;
  }
  if (session.error !== null && !isUnauthenticated(session.error)) {
    return <ErrorState error={session.error} onRetry={() => void session.refetch()} />;
  }
  return <LoadingPage />;
}

async function fetchSession({ client, signal }: QueryFunctionContext): Promise<Me> {
  const before = client.getQueryData<Me>(queryKeys.session);
  const me = await getMe({ signal });
  if (before !== undefined && before.user.id !== me.user.id) {
    // Somebody else has signed in in another tab. Nothing on this page is theirs.
    reloadPage();
    return before;
  }
  setCsrfToken(me.csrfToken);
  return me;
}

function isUnauthenticated(error: Error): boolean {
  return error instanceof ApiError && error.status === 401;
}
