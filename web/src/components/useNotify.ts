import { createContext, use } from 'react';

/** Shows short messages at the edge of the window. */
export interface Notify {
  success: (message: string) => void;
  error: (message: string) => void;
  /** Shows what went wrong with a request. It can be passed on as a mutation's `onError`. */
  failure: (error: unknown) => void;
}

/** What Notifier provides. */
export const NotifyContext = createContext<Notify | null>(null);

/** Returns the functions that show messages. They never change. */
export function useNotify(): Notify {
  const notify = use(NotifyContext);
  if (notify === null) {
    throw new Error('useNotify needs a Notifier');
  }
  return notify;
}
