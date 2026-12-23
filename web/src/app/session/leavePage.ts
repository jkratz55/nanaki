import { reloadPage } from './reloadPage';

let isLeaving = false;

/**
 * Leaves the application for another page, at most once. If the user comes back with the
 * browser's back button, the application starts afresh, so that nobody sees what was on the
 * screen before somebody signed out.
 */
export function leavePage(url: string): void {
  if (isLeaving) {
    return;
  }
  isLeaving = true;
  window.addEventListener('pageshow', (event) => {
    if (event.persisted) {
      reloadPage();
    }
  });
  window.location.assign(url);
}
