import { http, HttpResponse } from 'msw';
import { screen, waitFor, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { administrator } from '@/test/fixtures/session';
import { FakeEventSource } from '@/test/FakeEventSource';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';
import { routes } from './router';
import { leavePage } from './session/leavePage';

function signInAdministrator(waiting = 0) {
  server.use(
    http.get('/api/v1/me', () => HttpResponse.json(administrator)),
    http.get('/api/v1/change-requests', ({ request }) => {
      const query = new URL(request.url).searchParams;
      const total = query.get('needsApproval') === 'true' ? waiting : 99;
      return HttpResponse.json({ items: [], page: 1, pageSize: 1, total });
    }),
  );
}

const navigation = () => screen.findByRole('navigation', { name: 'Main' });

describe('routes', () => {
  it('begins with the instances, within the frame of the application', async () => {
    const { router } = renderRoutes(routes, '/');
    const links = within(await navigation()).getAllByRole('link');
    expect(links.map((link) => link.textContent)).toEqual(['Instances', 'Changes', 'Teams']);
    expect(screen.getByRole('link', { name: 'Provision' })).toHaveAttribute(
      'href',
      '/instances/new',
    );
    await waitFor(() => {
      expect(links[0]).toHaveAttribute('aria-current', 'page');
    });
    expect(router.state.location.pathname).toBe('/instances');
    expect(FakeEventSource.opened).toHaveLength(1);
  });

  it('shows administrators everything, and how much waits for them', async () => {
    signInAdministrator(3);
    renderRoutes(routes, '/teams');
    const menu = within(await navigation());
    expect(
      await menu.findByRole('link', { name: 'Changes 3 waiting for your approval' }),
    ).toBeVisible();
    expect(menu.getByRole('link', { name: 'Audit log' })).toHaveAttribute('href', '/admin/audit');
    // Every link leads to a page that exists.
    for (const link of menu.getAllByRole('link')) {
      const { router, unmount } = renderRoutes(routes, link.getAttribute('href') ?? '');
      await waitFor(() => {
        expect(router.state.initialized).toBe(true);
      });
      expect(router.state.matches.at(-1)?.route.path).not.toBe('*');
      unmount();
    }
  });

  it('hides the navigation on narrow screens until it is needed', async () => {
    vi.stubGlobal('innerWidth', 800);
    const { user, router } = renderRoutes(routes, '/instances');
    const button = await screen.findByRole('button', { name: 'Open the navigation' });
    expect(screen.queryByRole('navigation', { name: 'Main' })).toBeNull();
    await user.click(button);
    await user.click(within(await navigation()).getByRole('link', { name: 'Teams' }));
    expect(router.state.location.pathname).toBe('/teams');
    await waitFor(() => {
      expect(screen.queryByRole('navigation', { name: 'Main' })).toBeNull();
    });
  });

  it('counts again when a change request changes', async () => {
    signInAdministrator(1);
    renderRoutes(routes, '/teams');
    await screen.findByRole('link', { name: /^Changes 1 waiting/ });
    signInAdministrator(0);
    FakeEventSource.latest.open();
    FakeEventSource.latest.send('change_request.updated', 'a');
    expect(await screen.findByRole('link', { name: 'Changes' })).toBeVisible();
  });

  it('keeps administration from others', async () => {
    renderRoutes(routes, '/admin/audit');
    expect(await screen.findByText('Only for administrators')).toBeVisible();
    expect(await navigation()).toBeVisible();
  });

  it('says that a page does not exist, and leaves the navigation', async () => {
    const { user, router } = renderRoutes(routes, '/nonsense');
    await user.click(await screen.findByRole('link', { name: 'Go to the instances' }));
    expect(router.state.location.pathname).toBe('/instances');
    expect(await navigation()).toBeVisible();
  });

  it('asks nothing of the Portal on the page that follows signing out', async () => {
    const asked = vi.fn();
    server.events.on('request:start', asked);
    renderRoutes(routes, '/signed-out');
    const link = await screen.findByRole('link', { name: 'Sign in' });
    expect(link).toHaveAttribute('href', '/auth/login?returnTo=%2F');
    expect(asked).not.toHaveBeenCalled();
    expect(FakeEventSource.opened).toHaveLength(0);
    server.events.removeAllListeners();
  });

  it('signs out', async () => {
    const { user } = renderRoutes(routes, '/teams');
    await user.click(await screen.findByRole('button', { name: 'Account of Devin Developer' }));
    expect(screen.getByText('dev@example.com')).toBeVisible();
    await user.click(screen.getByRole('menuitem', { name: 'Sign out' }));
    await waitFor(() => {
      expect(leavePage).toHaveBeenCalledWith('https://id.example.com/logout');
    });
  });

  it('says so if signing out fails', async () => {
    server.use(http.post('/auth/logout', () => problem(500, 'internal', 'Internal error')));
    const { user } = renderRoutes(routes, '/teams');
    await user.click(await screen.findByRole('button', { name: 'Account of Devin Developer' }));
    await user.click(screen.getByRole('menuitem', { name: 'Sign out' }));
    expect(await screen.findByText('Internal error (request req-1)')).toBeVisible();
  });
});
