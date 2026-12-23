import { useEffect, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { followEvents } from './followEvents';

interface EventStreamProviderProps {
  children: ReactNode;
}

/** Keeps the query cache up to date with what the Portal reports, for as long as it is shown. */
export function EventStreamProvider({ children }: EventStreamProviderProps) {
  const queryClient = useQueryClient();
  useEffect(() => followEvents(queryClient), [queryClient]);
  return children;
}
