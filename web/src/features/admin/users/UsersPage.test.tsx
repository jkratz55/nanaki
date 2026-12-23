import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { users } from '@/test/fixtures/admin';
import { problem } from '@/test/problem';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

beforeEach(asAdministrator);

describe('UsersPage', () => {
  it('keeps what is searched for in the address', async () => {
    const asked: Record<string, string>[] = [];
    server.use(
      http.get('/api/v1/admin/users', ({ request }) => {
        asked.push(Object.fromEntries(new URL(request.url).searchParams));
        return HttpResponse.json({ items: users, page: 1, pageSize: 25, total: 3 });
      }),
    );
    const { user, router } = renderRoutes(routes, '/admin/users?page=2');
    await screen.findByRole('switch', { name: 'dev@example.com is an administrator' });
    await user.type(screen.getByRole('searchbox', { name: 'Name or e-mail' }), 'dev');
    await choose(user, screen.getByRole('combobox', { name: 'Show' }), 'Administrators');
    await waitFor(() => {
      expect(asked.at(-1)).toEqual({ page: '1', pageSize: '25', q: 'dev', isAdmin: 'true' });
    });
    await choose(user, screen.getByRole('combobox', { name: 'Show' }), 'Everybody else');
    await waitFor(() => {
      expect(asked.at(-1)).toMatchObject({ isAdmin: 'false' });
    });
    // Choosing something else takes the user back to the first page.
    expect(router.state.location.search).toBe('?kind=other&q=dev');
  });

  it('makes somebody an administrator, once this is confirmed', async () => {
    const sent = record('patch', '/admin/users/:id', { ...users[0], isAdmin: true });
    const { user } = renderRoutes(routes, '/admin/users');
    const toggle = await screen.findByRole('switch', {
      name: 'dev@example.com is an administrator',
    });
    await user.click(toggle);
    const dialog = within(await screen.findByRole('dialog', { name: /^Make .* administrator\?$/ }));
    expect(toggle).not.toBeChecked();
    expect(sent).toEqual([]);
    await user.click(dialog.getByRole('button', { name: 'Make administrator' }));
    expect(await screen.findByText(/is now an administrator$/)).toBeVisible();
    expect(sent).toEqual([{ path: `/admin/users/${users[0]?.id ?? ''}`, body: { isAdmin: true } }]);
  });

  it('does not let administrators remove themselves', async () => {
    renderRoutes(routes, '/admin/users');
    const toggle = await screen.findByRole('switch', {
      name: 'admin@example.com is an administrator',
    });
    expect(toggle).toBeChecked();
    expect(toggle).toBeDisabled();
  });

  it('says why somebody has to stay an administrator', async () => {
    // Whoever has never signed in has no name yet.
    const other = { ...users[2], isAdmin: true };
    server.use(
      http.get('/api/v1/admin/users', () =>
        HttpResponse.json({ items: [other], page: 1, pageSize: 25, total: 1 }),
      ),
    );
    record(
      'patch',
      '/admin/users/:id',
      problem(409, 'invalid_state', 'The configuration says so.'),
    );
    const { user } = renderRoutes(routes, '/admin/users');
    await user.click(
      await screen.findByRole('switch', { name: 'nadia@example.com is an administrator' }),
    );
    await screen.findByRole('dialog', { name: 'Remove nadia@example.com as an administrator?' });
    await user.click(screen.getByRole('button', { name: 'Remove administrator' }));
    expect(await screen.findByText('The configuration says so.')).toBeVisible();
  });
});
