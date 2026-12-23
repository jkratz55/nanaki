import { act, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { InstanceDetail, Operation } from '@/api/generated';
import { routes } from '@/app/router';
import { choose } from '@/test/choose';
import { FakeEventSource } from '@/test/FakeEventSource';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { finishedRestart, restart } from '@/test/fixtures/operation';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

/** Shows an instance on which an operation can be started. The answers can be changed. */
async function show(instance: InstanceDetail, operation: Operation = restart) {
  const portal = { instance, operation, sent: [] as unknown[] };
  server.use(
    http.get('/api/v1/instances/:id', () => HttpResponse.json(portal.instance)),
    http.post('/api/v1/instances/:id/operations', async ({ request }) => {
      portal.sent.push(await request.json());
      return HttpResponse.json(operation, { status: 202 });
    }),
    http.get('/api/v1/operations/:id', () => HttpResponse.json(portal.operation)),
  );
  const view = renderRoutes(routes, `/instances/${instance.id}`);
  await screen.findByRole('heading', { level: 1, name: instance.name });
  act(() => {
    FakeEventSource.latest.open();
  });
  return { ...view, portal };
}

const dialogOf = async (name: string) => within(await screen.findByRole('dialog', { name }));

describe('restarting', () => {
  it('needs the name in production, and then shows how it goes on', async () => {
    const { user, portal } = await show(redisInstance);
    await user.click(screen.getByRole('button', { name: 'Restart' }));
    const dialog = await dialogOf('Restart orders-cache?');
    expect(dialog.getByText(/the master last/)).toBeVisible();
    const confirm = dialog.getByRole('button', { name: 'Restart' });
    expect(confirm).toBeDisabled();
    await user.type(dialog.getByRole('textbox', { name: /^Type orders-cache/ }), 'orders-cache');
    await user.click(confirm);

    const progress = await dialogOf('Restart of orders-cache');
    expect(portal.sent).toEqual([{ kind: 'restart', confirmName: 'orders-cache' }]);
    expect(await progress.findByText('Queued')).toBeVisible();
    expect(progress.getByText('It goes on if you close this window.')).toBeVisible();
    portal.operation = finishedRestart;
    act(() => {
      FakeEventSource.latest.send('operation.updated', restart.id);
    });
    expect(await progress.findByText('3 pods replaced in 2 min 22 s.')).toBeVisible();
    expect(progress.queryByText('It goes on if you close this window.')).toBeNull();
    await user.click(progress.getByRole('button', { name: 'Close' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });

  it('may have ended before the answer to its start arrives, without another event', async () => {
    const { user, portal } = await show(dragonflyInstance);
    portal.operation = finishedRestart;
    portal.instance = { ...dragonflyInstance, status: 'updating' };
    await user.click(screen.getByRole('button', { name: 'Restart' }));
    await user.click(
      (await dialogOf('Restart sessions?')).getByRole('button', { name: 'Restart' }),
    );
    const progress = await dialogOf('Restart of sessions');
    expect(await progress.findByText('3 pods replaced in 2 min 22 s.')).toBeVisible();
    await user.click(progress.getByRole('button', { name: 'Close' }));
    expect((await screen.findAllByText('Updating'))[0]).toBeVisible();
  });

  it('needs no name elsewhere', async () => {
    const { user, portal } = await show({ ...dragonflyInstance, replicas: 1 });
    await user.click(screen.getByRole('button', { name: 'Restart' }));
    const dialog = await dialogOf('Restart sessions?');
    expect(dialog.getByText(/There is only one pod/)).toBeVisible();
    expect(dialog.queryByRole('textbox')).toBeNull();
    expect(dialog.queryByRole('alert')).toBeNull();
    await user.click(dialog.getByRole('button', { name: 'Restart' }));
    await dialogOf('Restart of sessions');
    expect(portal.sent).toEqual([{ kind: 'restart' }]);
  });

  it('warns if the data would be lost', async () => {
    const dragonfly = {
      shards: 1,
      snapshotCron: null,
      snapshotStorageGb: null,
      tieringStorageGb: null,
    };
    const { user } = await show({ ...dragonflyInstance, replicas: 1, dragonfly });
    await user.click(screen.getByRole('button', { name: 'Restart' }));
    const dialog = await dialogOf('Restart sessions?');
    expect(dialog.getByRole('alert')).toHaveTextContent('All data will be lost');
  });

  it('says why it cannot begin, but not the next time', async () => {
    const { user } = await show(dragonflyInstance);
    server.use(
      http.post('/api/v1/instances/:id/operations', () =>
        problem(503, 'cluster_offline', 'The cluster is not connected'),
      ),
    );
    await user.click(screen.getByRole('button', { name: 'Restart' }));
    const dialog = await dialogOf('Restart sessions?');
    await user.click(dialog.getByRole('button', { name: 'Restart' }));
    expect(await dialog.findByText(/The cluster is not connected/)).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Restart' }));
    expect((await dialogOf('Restart sessions?')).queryByRole('alert')).toBeNull();
  });
});

describe('flushing', () => {
  it('removes everything once the name is typed', async () => {
    const { user, portal } = await show(dragonflyInstance, { ...restart, kind: 'flush' });
    await user.click(screen.getByRole('button', { name: 'Flush' }));
    const dialog = await dialogOf('Flush sessions?');
    expect(dialog.getByRole('alert')).toHaveTextContent('All keys in all databases');
    const confirm = dialog.getByRole('button', { name: 'Flush all databases' });
    expect(confirm).toBeDisabled();
    await user.type(dialog.getByRole('textbox', { name: /^Type sessions/ }), 'sessions');
    await user.click(confirm);
    await dialogOf('Flush of sessions');
    expect(portal.sent).toEqual([{ kind: 'flush', params: {}, confirmName: 'sessions' }]);
  });

  it('removes only what is in one database', async () => {
    const { user, portal } = await show(redisInstance);
    await user.click(screen.getByRole('button', { name: 'Flush' }));
    const dialog = await dialogOf('Flush orders-cache?');
    const scope = dialog.getByRole('combobox', { name: 'What to remove' });
    await choose(user, scope, 'Database 0');
    expect(dialog.getByRole('alert')).toHaveTextContent('All keys in database 0 will be removed');
    await user.type(dialog.getByRole('textbox', { name: /^Type/ }), 'orders-cache');
    await user.click(dialog.getByRole('button', { name: 'Flush database 0' }));
    await waitFor(() => {
      expect(portal.sent).toEqual([
        { kind: 'flush', params: { db: 0 }, confirmName: 'orders-cache' },
      ]);
    });
  });

  it('starts from everything again the next time', async () => {
    const { user } = await show(redisInstance);
    await user.click(screen.getByRole('button', { name: 'Flush' }));
    const dialog = await dialogOf('Flush orders-cache?');
    const scope = dialog.getByRole('combobox', { name: 'What to remove' });
    await choose(user, scope, 'Database 15');
    await user.click(dialog.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Flush' }));
    const again = await dialogOf('Flush orders-cache?');
    expect(again.getByRole('button', { name: 'Flush all databases' })).toBeVisible();
  });
});

describe('rotating the password', () => {
  async function open(instance: InstanceDetail) {
    const view = await show(instance, { ...restart, kind: 'rotate_credentials' });
    await view.user.click(screen.getByRole('button', { name: 'More actions' }));
    await view.user.click(screen.getByRole('menuitem', { name: 'Rotate password' }));
    const dialog = await dialogOf(`Rotate the password of ${instance.name}?`);
    return { ...view, dialog };
  }

  it('explains that both passwords of Redis work for a while', async () => {
    const { user, dialog, portal } = await open(redisInstance);
    expect(dialog.getByText(/both the new and the previous password work/)).toBeVisible();
    expect(dialog.getByText(/^Azure Key Vault gets/)).toHaveTextContent('redis-orders-cache');
    expect(dialog.queryByRole('alert')).toBeNull();
    await user.type(dialog.getByRole('textbox', { name: /^Type/ }), 'orders-cache');
    await user.click(dialog.getByRole('button', { name: 'Rotate password' }));
    await dialogOf('Password rotation of orders-cache');
    expect(portal.sent).toEqual([{ kind: 'rotate_credentials', confirmName: 'orders-cache' }]);
  });

  it('explains that Dragonfly has only one password', async () => {
    const { permissions } = redisInstance;
    const { dialog } = await open({ ...dragonflyInstance, permissions });
    expect(dialog.getByText(/^New connections need the new password at once/)).toBeVisible();
    expect(dialog.queryByText(/Azure Key Vault/)).toBeNull();
  });

  it('says if something else has to finish first', async () => {
    const { dialog } = await open({
      ...redisInstance,
      rollout: { ...redisInstance.rollout, inProgress: true },
      credentials: { ...redisInstance.credentials, rotationPhase: 'DualPassword' },
    });
    expect(dialog.getByText(/^Pods are being replaced/)).toBeVisible();
    expect(dialog.getByText(/^An earlier rotation/)).toBeVisible();
  });
});

describe('what is being done already', () => {
  const activeOperation = {
    id: restart.id,
    kind: 'restart',
    status: 'running',
    createdAt: restart.createdAt,
  } as const;

  it('is shown to everybody, and blocks everything else', async () => {
    const { user, portal } = await show({ ...redisInstance, activeOperation });
    for (const name of ['Restart', 'Flush']) {
      expect(screen.getByRole('button', { name })).toBeDisabled();
    }
    await user.hover(screen.getByRole('button', { name: 'Flush' }).parentElement ?? document.body);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Restart in progress');
    await user.click(screen.getByRole('button', { name: 'More actions' }));
    const rotate = screen.getByRole('menuitem', { name: /^Rotate password/ });
    expect(rotate).toHaveAttribute('aria-disabled', 'true');
    await user.keyboard('{Escape}');

    portal.operation = { ...restart, status: 'running', progress: finishedRestart.progress };
    await user.click(screen.getByRole('button', { name: 'Restart in progress' }));
    const dialog = await dialogOf('Restart of orders-cache');
    expect(await dialog.findByText('1/3 pods restarted')).toBeVisible();
  });

  it('is not possible for those who may only look', async () => {
    const permissions = { ...redisInstance.permissions, operate: false, rotateCredentials: false };
    const { user } = await show({ ...redisInstance, permissions });
    expect(screen.queryByRole('button', { name: 'Restart' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Flush' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'More actions' }));
    expect(screen.queryByRole('menuitem', { name: 'Rotate password' })).toBeNull();
  });
});
