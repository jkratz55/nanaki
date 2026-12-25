import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { InstanceDetail } from '@/api/generated';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { creation } from '@/test/fixtures/changeRequest';
import { redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

async function openMenu() {
  const view = renderRoutes(routes, `/instances/${redisInstance.id}`);
  await view.user.click(await screen.findByRole('button', { name: 'More actions' }));
  return view;
}

async function open(instance: InstanceDetail = redisInstance) {
  asAdministrator();
  server.use(http.get('/api/v1/instances/:id', () => HttpResponse.json(instance)));
  const view = await openMenu();
  await view.user.click(screen.getByRole('menuitem', { name: 'Apply environment settings' }));
  const dialog = within(await screen.findByRole('dialog', { name: /^Apply environment settings/ }));
  return { ...view, dialog };
}

/** Accepts the change and returns what was sent. */
function acceptChanges() {
  const sent: { body: unknown; etag: string | null }[] = [];
  server.use(
    http.put('/api/v1/instances/:id', async ({ request }) => {
      sent.push({ body: await request.json(), etag: request.headers.get('If-Match') });
      return HttpResponse.json(
        { instance: redisInstance, changeRequest: { ...creation, type: 'update', diff: [] } },
        { status: 202 },
      );
    }),
  );
  return sent;
}

describe('ApplySettingsDialog', () => {
  it('asks for the manifests to be written anew', async () => {
    const sent = acceptChanges();
    const { user, dialog } = await open();
    expect(dialog.queryByText(/edited in the fleet repository/)).toBeNull();
    await user.click(dialog.getByRole('button', { name: 'Apply settings' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(sent).toEqual([{ body: { renderAgain: true }, etag: redisInstance.desiredSpecEtag }]);
    expect(screen.getByText('The settings are on their way to orders-cache')).toBeVisible();
  });

  it('says that manual edits are lost', async () => {
    const sent = acceptChanges();
    const { user, dialog } = await open({ ...redisInstance, manifestDrift: true });
    expect(dialog.getByText(/edited in the fleet repository by hand/)).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Apply settings' }));
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ renderAgain: true, overwriteManualEdits: true });
    });
  });

  it('says that the data of a single pod without snapshots may be lost', async () => {
    const sent = acceptChanges();
    const { user, dialog } = await open({
      ...redisInstance,
      resourceKind: 'dragonfly',
      replicas: 1,
      dragonfly: { shards: 4, snapshotCron: null, snapshotStorageGb: null, tieringStorageGb: null },
    });
    expect(dialog.getByText(/^All data of the instance will be lost if/)).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Apply settings' }));
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ renderAgain: true, acknowledgeDataLoss: true });
    });
  });

  it('stays open and says why it did not work', async () => {
    server.use(
      http.put('/api/v1/instances/:id', () => problem(409, 'change_in_progress', 'Another change')),
    );
    const { user, dialog } = await open();
    await user.click(dialog.getByRole('button', { name: 'Apply settings' }));
    expect(await dialog.findByText('Another change')).toBeVisible();
  });

  it('is only for administrators', async () => {
    await openMenu();
    expect(screen.queryByRole('menuitem', { name: 'Apply environment settings' })).toBeNull();
  });
});
