import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { createBrowserRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { config } from 'zod';
import { configureClient } from '@/api/client';
import { App } from '@/app/App';
import { createQueryClient } from '@/app/queryClient';
import { routes } from '@/app/router';
import { goToLogin } from '@/app/session/login';

// The Content-Security-Policy does not allow to compile validators (SPEC §13.15).
config({ jitless: true });

const root = document.getElementById('root');
if (root === null) {
  throw new Error('index.html has no element "root"');
}
configureClient(goToLogin);
createRoot(root).render(
  <StrictMode>
    <App queryClient={createQueryClient()}>
      <RouterProvider router={createBrowserRouter(routes)} />
    </App>
  </StrictMode>,
);
