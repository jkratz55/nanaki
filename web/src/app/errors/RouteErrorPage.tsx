import { isRouteErrorResponse, useRouteError } from 'react-router';
import { ErrorState } from '@/components/ErrorState';
import { reloadPage } from '../session/reloadPage';
import NotFoundPage from './NotFoundPage';

/**
 * Shown instead of a page that failed. One reason is an update of Nanaki: the browser cannot
 * load further parts of the version that it runs. Reloading the page helps.
 */
export default function RouteErrorPage() {
  const error = useRouteError();
  if (isRouteErrorResponse(error) && error.status === 404) {
    return <NotFoundPage />;
  }
  return <ErrorState error={error instanceof Error ? error : undefined} onRetry={reloadPage} />;
}
