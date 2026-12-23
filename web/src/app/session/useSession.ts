import { createContext, use } from 'react';
import type { Me } from '@/api/generated';

/** The signed-in user. SessionProvider provides it. */
export const SessionContext = createContext<Me | null>(null);

/** Returns the signed-in user and their teams. */
export function useSession(): Me {
  const session = use(SessionContext);
  if (session === null) {
    throw new Error('useSession needs a SessionProvider');
  }
  return session;
}
