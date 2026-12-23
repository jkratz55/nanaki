import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { routes } from '@/app/router';
import { productionEnvironment } from '@/test/fixtures/catalog';
import { creation } from '@/test/fixtures/changeRequest';
import { redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

async function open() {
  const view = renderRoutes(routes, `/instances/${redisInstance.id}`);
  await view.user.click(await screen.findByRole('button', { name: 'More actions' }));
  await view.user.click(screen.getByRole('menuitem', { name: 'Delete' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Delete orders-cache?' }));
  return { ...view, dialog };
}

describe('DeleteInstanceDialog', () => {
  it('deletes the instance once its name is typed', async () => {
    const sent: unknown[] = [];
    server.use(
      http.post('/api/v1/instances/:id/delete', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json(
          { changeRequest: { ...creation, type: 'delete' } },
          { status: 202 },
        );
      }),
    );
    const { user, dialog } = await open();
    expect(dialog.getByText(/^All data of this instance/)).toBeVisible();
    expect(await dialog.findByText(/^Somebody has to approve/)).toBeVisible();
    const confirm = dialog.getByRole('button', { name: 'Delete instance' });
    expect(confirm).toBeDisabled();
    await user.type(dialog.getByRole('textbox', { name: 'Reason (optional)' }), ' Unused ');
    await user.type(dialog.getByRole('textbox', { name: /^Type orders-cache/ }), 'orders-cache');
    await user.click(confirm);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(sent).toEqual([{ confirmName: 'orders-cache', reason: 'Unused' }]);
    expect(screen.getByText('The deletion of orders-cache is on its way')).toBeVisible();
  });

  it('says so if nobody has to approve', async () => {
    server.use(
      http.get('/api/v1/catalog/environments', () =>
        HttpResponse.json({ items: [{ ...productionEnvironment, mergePolicy: 'auto' }] }),
      ),
    );
    const { dialog } = await open();
    expect(await dialog.findByText(/^This happens at once/)).toBeVisible();
  });

  it('promises nothing if it does not know who has to approve', async () => {
    server.use(
      http.get('/api/v1/catalog/environments', () => problem(403, 'forbidden', 'Not now')),
    );
    const { dialog } = await open();
    expect(dialog.getByText(/the name can be used again/)).toBeVisible();
    expect(dialog.queryByText(/This happens at once|has to approve/)).toBeNull();
  });

  it('stays open and says why it did not work', async () => {
    server.use(
      http.post('/api/v1/instances/:id/delete', () =>
        problem(409, 'change_in_progress', 'Another change is waiting'),
      ),
    );
    const { user, dialog } = await open();
    await user.type(dialog.getByRole('textbox', { name: /^Type orders-cache/ }), 'orders-cache');
    await user.click(dialog.getByRole('button', { name: 'Delete instance' }));
    expect(await dialog.findByText('Another change is waiting')).toBeVisible();
    await user.type(dialog.getByRole('textbox', { name: 'Reason (optional)' }), 'Unused');
    await user.click(dialog.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    // The next attempt begins afresh.
    await user.click(screen.getByRole('button', { name: 'More actions' }));
    await user.click(screen.getByRole('menuitem', { name: 'Delete' }));
    const again = within(await screen.findByRole('dialog'));
    expect(again.queryByText('Another change is waiting')).toBeNull();
    expect(again.getByRole('textbox', { name: 'Reason (optional)' })).toHaveValue('');
  });

  it('waits for an open change', async () => {
    const openChangeRequest = { id: creation.id, type: 'update', status: 'pr_open' };
    server.use(
      http.get('/api/v1/instances/:id', () =>
        HttpResponse.json({ ...redisInstance, openChangeRequest }),
      ),
    );
    const { user } = renderRoutes(routes, `/instances/${redisInstance.id}`);
    await user.click(await screen.findByRole('button', { name: 'More actions' }));
    const item = screen.getByRole('menuitem', { name: /^Delete/ });
    expect(item).toHaveAttribute('aria-disabled', 'true');
    expect(item).toHaveTextContent('Another change is waiting to be merged');
  });
});
