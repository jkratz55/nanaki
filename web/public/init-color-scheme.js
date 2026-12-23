// Puts the class "light" or "dark" on <html> before the application is drawn, so that the
// page does not flash in the wrong colours. MUI's own script for this is an inline script,
// which the Content-Security-Policy forbids (SPEC §15.3).
(function () {
  'use strict';
  let mode = null;
  try {
    mode = localStorage.getItem('mui-mode'); // MUI writes it.
  } catch {
    // Storage is blocked. The system's setting applies.
  }
  if (mode !== 'light' && mode !== 'dark') {
    mode = matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  }
  document.documentElement.classList.add(mode);
})();
