import { leavePage } from './leavePage';

/** Returns the address that signs the user in and then leads back to a page of Nanaki. */
export function loginUrl(returnTo: string): string {
  return `/auth/login?${new URLSearchParams({ returnTo }).toString()}`;
}

/** Signs the user in and returns to the current page. */
export function goToLogin(): void {
  leavePage(loginUrl(window.location.pathname + window.location.search));
}
