import { ApiError } from './ApiError';
import { client } from './generated/client.gen';

const safeMethods = ['GET', 'HEAD'];

let csrfToken: string | null = null;

/** Sets the token that proves that a request comes from this page. It belongs to the session. */
export function setCsrfToken(token: string | null): void {
  csrfToken = token;
}

/** Returns the headers that a request with the given method needs. */
export function csrfHeaders(method: string): Record<string, string> {
  return csrfToken === null || safeMethods.includes(method) ? {} : { 'X-CSRF-Token': csrfToken };
}

/**
 * Prepares the generated client. Its functions return the content of the answer, or throw an
 * ApiError. Call it once, before the first request.
 *
 * @param onUnauthenticated Called whenever the Portal says that the user is not signed in.
 */
export function configureClient(onUnauthenticated: () => void): void {
  client.setConfig({
    credentials: 'same-origin',
    // Looked up for each request, because tests replace it.
    fetch: (request) => globalThis.fetch(request),
  });
  client.interceptors.request.clear();
  client.interceptors.request.use((request) => {
    for (const [name, value] of Object.entries(csrfHeaders(request.method))) {
      request.headers.set(name, value);
    }
    return request;
  });
  client.interceptors.error.clear();
  client.interceptors.error.use((cause, response, request) => {
    // Not a failure: nobody needs the answer any more.
    if (request?.signal.aborted === true) {
      return cause;
    }
    const error = ApiError.from(cause, response);
    if (error.status === 401) {
      onUnauthenticated();
    }
    return error;
  });
}
