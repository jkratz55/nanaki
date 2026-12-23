import { screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { DragonflyLicense } from '@/api/generated';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { license } from '@/test/fixtures/admin';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

beforeEach(asAdministrator);

function show(change: Partial<DragonflyLicense> = {}) {
  server.use(
    http.get('/api/v1/admin/dragonfly-license', () => HttpResponse.json({ ...license, ...change })),
  );
  renderRoutes(routes, '/admin/license');
}

describe('LicensePage', () => {
  it('shows what is used, what is asked for and by whom', async () => {
    show();
    const bar = await screen.findByRole('progressbar', { name: 'vCPUs used' });
    expect(bar).toHaveAttribute('aria-valuenow', '24');
    expect(bar).toHaveAttribute('aria-valuetext', '24 of 100 vCPUs used');
    expect(
      screen.getByText('8 more vCPUs needed by changes that are not merged yet'),
    ).toBeVisible();
    expect(screen.getByText(/refuses changes that exceed the limit/)).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
    const [, row] = screen.getAllByRole('row');
    expect(row).toHaveTextContent('sessionsUnmanagedaks-prod2.1.024');
  });

  it('warns when changes would exceed the limit', async () => {
    show({ used: 98 });
    expect(await screen.findByRole('alert')).toHaveTextContent('more than the license allows');
  });

  it('shows no bar without a limit', async () => {
    show({ limit: 0, reserved: 0, instances: [], enforced: false });
    expect(await screen.findByText('24 vCPUs used')).toBeVisible();
    expect(screen.queryByRole('progressbar', { name: 'vCPUs used' })).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByText(/configured not to limit them/)).toBeVisible();
  });
});
