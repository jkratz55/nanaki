import { ApiError } from '@/api/ApiError';

/**
 * Says in a sentence for the user what went wrong. If the Portal is at fault, the sentence
 * contains what an administrator needs to find the request in the log.
 */
export function errorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) {
    return 'Something unexpected went wrong. Reloading the page may help.';
  }
  return error.status >= 500 && error.requestId !== undefined
    ? `${error.message} (request ${error.requestId})`
    : error.message;
}
