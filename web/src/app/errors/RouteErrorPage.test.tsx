import { screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderRoutes } from '@/test/renderWithProviders';
import { reloadPage } from '../session/reloadPage';
import RouteErrorPage from './RouteErrorPage';

describe('RouteErrorPage', () => {
  it('offers to reload when a part of the application cannot be loaded', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const lazy = () => Promise.reject(new TypeError('Failed to fetch /assets/page-1f3a.js'));
    const { user } = renderRoutes([{ path: '/', lazy, ErrorBoundary: RouteErrorPage }]);
    expect(await screen.findByRole('alert')).toHaveTextContent('Reloading the page may help');
    expect(screen.queryByText(/1f3a/)).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(reloadPage).toHaveBeenCalledOnce();
  });

  it('does not take an address that does not exist for a failure', async () => {
    renderRoutes([{ path: '/', ErrorBoundary: RouteErrorPage }], '/nonsense');
    expect(await screen.findByText('Page not found')).toBeVisible();
  });
});
