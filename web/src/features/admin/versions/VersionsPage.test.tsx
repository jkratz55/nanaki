import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { adminVersions } from '@/test/fixtures/admin';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

beforeEach(asAdministrator);

const field = (name: string) => screen.findByRole('textbox', { name });

describe('VersionsPage', () => {
  it('asks for one engine if the address says so', async () => {
    const asked: string[] = [];
    server.use(
      http.get('/api/v1/admin/versions', ({ request }) => {
        asked.push(new URL(request.url).searchParams.get('engine') ?? '');
        return HttpResponse.json({ items: adminVersions, page: 2, pageSize: 25, total: 60 });
      }),
    );
    const { user, router } = renderRoutes(routes, '/admin/versions?engine=redis&page=2');
    await screen.findByRole('button', { name: 'Edit Redis 8.12.0' });
    await choose(user, screen.getByRole('combobox', { name: 'Engine' }), 'Dragonfly');
    await waitFor(() => {
      expect(asked).toEqual(['redis', 'dragonfly']);
    });
    // The second page may not exist any more.
    expect(router.state.location.search).toBe('?engine=dragonfly');
  });

  it('adds a version', async () => {
    const sent = record('post', '/admin/versions', adminVersions[0]);
    const { user } = renderRoutes(routes, '/admin/versions');
    await user.click(await screen.findByRole('button', { name: 'New version' }));
    await user.type(await field('Version'), '8.14');
    await user.type(await field('Image'), 'redis');
    await user.click(screen.getByRole('button', { name: 'Add version' }));
    expect(await field('Version')).toHaveAccessibleDescription('Must be like 8.12.2');
    expect(await field('Image')).toHaveAccessibleDescription(/a repository and a tag/);
    await user.type(await field('Version'), '.0');
    await user.type(await field('Image'), ':8.14.0');
    await user.click(screen.getByRole('button', { name: 'Add version' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([
        {
          engine: 'redis',
          version: '8.14.0',
          image: 'redis:8.14.0',
          status: 'active',
          isDefault: false,
          notes: '',
          licenseNote: '',
          countsTowardVcpuLimit: false,
        },
      ]);
    });
  });

  it('refuses to retire the default', async () => {
    const sent = record('patch', '/admin/versions/:id', adminVersions[2]);
    const { user } = renderRoutes(routes, '/admin/versions');
    await user.click(await screen.findByRole('button', { name: 'Edit Redis 8.12.0' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Edit Redis 8.12.0' }));
    expect(dialog.getByRole('textbox', { name: 'Version' })).toBeDisabled();
    await choose(user, dialog.getByRole('combobox', { name: 'Status' }), 'Deprecated');
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    expect(await dialog.findByText(/Only an active version can be the default/)).toBeVisible();
    await user.click(dialog.getByRole('switch', { name: 'Default' }));
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent).toEqual([
        {
          path: `/admin/versions/${adminVersions[2]?.id ?? ''}`,
          body: { status: 'deprecated', isDefault: false },
        },
      ]);
    });
  });
});
