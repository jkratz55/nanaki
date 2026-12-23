import { screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { adminCostCenter } from '@/test/fixtures/admin';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';

beforeEach(asAdministrator);

it('creates a cost center, whose code has to fit into a label', async () => {
  const sent = record('post', '/admin/cost-centers', adminCostCenter);
  const { user } = renderRoutes(routes, '/admin/cost-centers');
  await user.click(await screen.findByRole('button', { name: 'New cost center' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'New cost center' }));
  const code = dialog.getByRole('textbox', { name: 'Code' });
  await user.type(code, 'CC 1');
  await user.type(dialog.getByRole('textbox', { name: 'Name' }), 'One');
  await user.click(dialog.getByRole('button', { name: 'Create cost center' }));
  expect(code).toBeInvalid();
  await user.clear(code);
  await user.type(code, 'CC-1');
  await user.click(dialog.getByRole('button', { name: 'Create cost center' }));
  await waitFor(() => {
    expect(sent.map(({ body }) => body)).toEqual([{ code: 'CC-1', name: 'One', active: true }]);
  });
});

it('retires a cost center', async () => {
  const sent = record('patch', '/admin/cost-centers/:id', adminCostCenter);
  const { user } = renderRoutes(routes, '/admin/cost-centers');
  await user.click(await screen.findByRole('button', { name: 'Edit CC-4411' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Edit CC-4411' }));
  expect(dialog.getByRole('textbox', { name: 'Code' })).toBeDisabled();
  await user.click(dialog.getByRole('switch', { name: 'Active' }));
  await user.click(dialog.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(sent).toEqual([
      { path: `/admin/cost-centers/${adminCostCenter.id}`, body: { active: false } },
    ]);
  });
});
