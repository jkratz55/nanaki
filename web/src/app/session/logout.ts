import { ApiError } from '@/api/ApiError';
import { csrfHeaders } from '@/api/client';
import { leavePage } from './leavePage';

/**
 * Signs the user out of Nanaki and then of the identity provider, which leads to /signed-out.
 * Throws an ApiError if it fails.
 */
export async function logout(): Promise<void> {
  let response: Response | undefined;
  let body: unknown;
  try {
    // Not part of the API's contract, because it is about cookies (SPEC §13.3.1).
    response = await fetch('/auth/logout', { method: 'POST', headers: csrfHeaders('POST') });
    body = await response.json();
  } catch (cause) {
    throw ApiError.from(cause, response);
  }
  if (response.status === 401) {
    leavePage('/signed-out'); // The session had already ended.
    return;
  }
  if (!response.ok || !hasLogoutUrl(body)) {
    throw ApiError.from(body, response);
  }
  leavePage(body.logoutUrl);
}

function hasLogoutUrl(value: unknown): value is { logoutUrl: string } {
  return (
    typeof value === 'object' &&
    value !== null &&
    'logoutUrl' in value &&
    typeof value.logoutUrl === 'string'
  );
}
