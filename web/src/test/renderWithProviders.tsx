import type { ReactElement } from 'react';
import { render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMemoryRouter, RouterProvider, type RouteObject } from 'react-router';
import { App } from '@/app/App';
import { createQueryClient } from '@/app/queryClient';

/** Shows the page at an address, with everything that main.tsx provides. */
export function renderRoutes(routes: RouteObject[], address = '/') {
  const queryClient = createQueryClient();
  // The policy stays, but nobody waits for the second attempt.
  queryClient.setDefaultOptions({
    queries: { ...queryClient.getDefaultOptions().queries, retryDelay: 0 },
  });
  const router = createMemoryRouter(routes, { initialEntries: [address] });
  const view = render(
    <App queryClient={queryClient}>
      <RouterProvider router={router} />
    </App>,
  );
  return { ...view, queryClient, router, user: userEvent.setup() };
}

/** Shows a single component, with everything that main.tsx provides. */
export function renderWithProviders(element: ReactElement) {
  return renderRoutes([{ path: '*', element }]);
}
