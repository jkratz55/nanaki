import type { ReactNode } from 'react';
import { ApiError } from '@/api/ApiError';
import { ErrorState } from './ErrorState';

/** What came of one or several requests. The result of `useQuery` is one. */
export interface Loadable<T> {
  data: T | undefined;
  error: Error | null;
  refetch: () => unknown;
}

interface QueryBoundaryProps<T> {
  query: Loadable<T>;
  /** Shown while loading. It should have the shape of the content. */
  skeleton: ReactNode;
  children: (data: T) => ReactNode;
}

/**
 * Shows the result of a query, or that it is loading, or what went wrong. What was loaded
 * before stays if it cannot be refreshed, unless it is gone or no longer meant for the user.
 */
export function QueryBoundary<T>({ query, skeleton, children }: QueryBoundaryProps<T>) {
  const { data, error } = query;
  if (error !== null && (data === undefined || isGone(error))) {
    return <ErrorState error={error} onRetry={() => void query.refetch()} />;
  }
  return data === undefined ? skeleton : children(data);
}

function isGone(error: Error): boolean {
  return error instanceof ApiError && (error.status === 403 || error.status === 404);
}
