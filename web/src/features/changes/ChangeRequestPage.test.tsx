import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { ChangeRequest } from '@/api/generated';
import { routes } from '@/app/router';
import { creation } from '@/test/fixtures/changeRequest';
import { redisInstance } from '@/test/fixtures/instance';
import { administrator } from '@/test/fixtures/session';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const update: ChangeRequest = {
  ...creation,
  type: 'update',
  reason: 'Sale next week',
  diff: [
    { field: 'memoryMb', from: 1024, to: 2048 },
    { field: 'config.timeout', from: null, to: '300' },
  ],
};
const decidable = { approve: true, reject: true, cancel: false, retry: false };

async function show(change: ChangeRequest) {
  server.use(http.get(`/api/v1/change-requests/${change.id}`, () => HttpResponse.json(change)));
  const view = renderRoutes(routes, `/changes/${change.id}`);
  await screen.findByRole('heading', { level: 1 });
  return view;
}

/** Carries out an action, and records with what. */
function accept(action: string, result: ChangeRequest) {
  const sent: unknown[] = [];
  server.use(
    http.post(`/api/v1/change-requests/${creation.id}/${action}`, async ({ request }) => {
      const text = await request.text();
      sent.push(text === '' ? null : JSON.parse(text));
      return HttpResponse.json(result);
    }),
  );
  return sent;
}

const alerts = () => screen.queryAllByRole('alert').map((alert) => alert.textContent);

describe('ChangeRequestPage', () => {
  it('shows what changes, why and how far it is', async () => {
    await show(update);
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Change of orders-cache');
    expect(screen.getByRole('article')).toHaveTextContent('Awaiting approval');
    expect(screen.getByText('Sale next week')).toBeVisible();
    const cells = screen
      .getAllByRole('row')
      .map((row) => [...row.children].map(({ textContent }) => textContent));
    expect(cells).toEqual([
      ['Field', 'Before', 'After'],
      ['Memory per pod', '1 GiB', '2 GiB'],
      ['timeout', 'Default', '300'],
    ]);
    expect(
      within(screen.getByRole('region', { name: 'Progress' })).getByText('Approved'),
    ).toBeVisible();
    expect(screen.getByRole('link', { name: 'Pull request 7' })).toHaveAttribute(
      'href',
      'https://git.example.com/pull-requests/7',
    );
    expect(screen.getByRole('link', { name: 'Show the instance' })).toHaveAttribute(
      'href',
      `/instances/${redisInstance.id}`,
    );
    expect(alerts()).toEqual([]);
  });

  it('shows a new instance without a state before', async () => {
    await show({ ...creation, diff: [{ field: 'engine', from: null, to: 'redis' }] });
    const [header, row] = screen.getAllByRole('row');
    expect(header).toHaveTextContent('FieldValue');
    expect(row).toHaveTextContent('EngineRedis');
    expect(screen.queryByRole('region', { name: 'Reason' })).toBeNull();
  });

  it('warns about a deletion', async () => {
    await show({ ...creation, type: 'delete' });
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Deletion of orders-cache');
    expect(screen.getByText(/orders-cache will be deleted, with all its data/)).toBeVisible();
  });

  it('explains a change that only overwrites manual edits', async () => {
    const message = 'What was edited will be overwritten.';
    await show({
      ...update,
      diff: [],
      consequences: [{ code: 'manual_edits_overwritten', message }],
    });
    expect(screen.getByText(/and without what was edited in the fleet repository/)).toBeVisible();
    expect(alerts()).toEqual([message]);
  });

  it('explains a change that only applies the settings of the environment', async () => {
    await show({ ...update, diff: [] });
    expect(
      screen.getByText(/written anew, with the current settings of the environment\.$/),
    ).toBeVisible();
  });

  it('tells whoever approves a change what it brings about', async () => {
    const message = 'All data of the instance will be lost.';
    const { user } = await show({
      ...update,
      permissions: decidable,
      consequences: [{ code: 'data_loss', message }],
    });
    expect(alerts()).toEqual([message]);
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Approve this change?' }));
    expect(dialog.getByText(message)).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Reject' }));
    const rejection = within(await screen.findByRole('dialog'));
    expect(rejection.queryByText(message)).toBeNull();
  });

  it('tells whoever approves a deletion what is deleted', async () => {
    const { user } = await show({ ...creation, type: 'delete', permissions: decidable });
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Approve this change?' }));
    expect(dialog.getByText(/^orders-cache will be deleted, with all its data/)).toBeVisible();
  });

  it.each<[Partial<ChangeRequest>, RegExp]>([
    [{ status: 'failed', error: 'The branch exists' }, /^The branch exists$/],
    [{ mergeBlockedReason: 'Builds are missing' }, /cannot be merged: Builds are missing$/],
    [{ status: 'merged', applyDelayed: true }, /^The change was merged a while ago/],
    [{ pendingAction: 'cancel' }, /is being cancelled/],
    [{ pendingAction: 'reject' }, /is being rejected/],
    [
      {
        approval: { source: 'portal', by: 'ada', at: creation.updatedAt },
        mergeBlockedReason: 'Builds are missing',
      },
      /cannot be merged/,
    ],
    [
      {
        approval: { source: 'portal', by: 'ada', at: creation.updatedAt },
        pendingAction: 'cancel',
      },
      /is being cancelled/,
    ],
    [
      { approval: { source: 'portal', by: 'ada', at: creation.updatedAt } },
      /^Approved. The pull request is being merged/,
    ],
  ])('points out %o', async (changed, text) => {
    await show({ ...update, ...changed });
    expect(alerts()).toEqual([expect.stringMatching(text)]);
  });

  it('approves with or without a comment', async () => {
    const approval = { source: 'portal', by: 'ada', at: creation.updatedAt } as const;
    const approved = { ...update, approval, permissions: { ...decidable, approve: false } };
    const sent = accept('approve', approved);
    const { user } = await show({ ...update, permissions: decidable });
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Approve this change?' }));
    await user.click(dialog.getByRole('button', { name: 'Approve' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(sent).toEqual([{}]);
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Reject' })).toBeVisible();
    expect(screen.getByText(/^Approved. The change will be merged in a moment/)).toBeVisible();
  });

  it('rejects only with a comment', async () => {
    const sent = accept('reject', { ...update, pendingAction: 'reject' });
    const { user } = await show({ ...update, permissions: decidable });
    await user.click(screen.getByRole('button', { name: 'Reject' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Reject this change?' }));
    const confirm = dialog.getByRole('button', { name: 'Reject' });
    await user.type(dialog.getByRole('textbox', { name: /^Comment/ }), '  ');
    expect(confirm).toBeDisabled();
    await user.type(dialog.getByRole('textbox', { name: /^Comment/ }), 'Too big ');
    await user.click(confirm);
    await waitFor(() => {
      expect(sent).toEqual([{ comment: 'Too big' }]);
    });
  });

  it('forgets the comment of a decision that was not made', async () => {
    const { user } = await show({ ...update, permissions: decidable });
    await user.click(screen.getByRole('button', { name: 'Reject' }));
    const dialog = within(await screen.findByRole('dialog'));
    await user.type(dialog.getByRole('textbox'), 'Too big');
    await user.click(dialog.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Approve' }));
    expect(within(await screen.findByRole('dialog')).getByRole('textbox')).toHaveValue('');
  });

  it('cancels', async () => {
    const sent = accept('cancel', { ...update, pendingAction: 'cancel' });
    const { user } = await show(update);
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Cancel change' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Cancel this change?' }));
    expect(dialog.queryByRole('textbox')).toBeNull();
    await user.click(dialog.getByRole('button', { name: 'Cancel change' }));
    expect(await screen.findByText('This change is being cancelled.')).toBeVisible();
    expect(sent).toEqual([null]);
  });

  it('goes to the new change when a failed one is tried again', async () => {
    const again = { ...update, id: '01a2a330-0000-7000-8000-000000000299', reason: 'Again' };
    accept('retry', again);
    server.use(http.get(`/api/v1/change-requests/${again.id}`, () => HttpResponse.json(again)));
    const permissions = { approve: false, reject: false, cancel: false, retry: true };
    const { user, router } = await show({ ...update, status: 'failed', permissions });
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    const dialog = within(await screen.findByRole('dialog'));
    await user.click(dialog.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('Again')).toBeVisible();
    expect(router.state.location.pathname).toBe(`/changes/${again.id}`);
  });

  it('stays open and says why an action did not work', async () => {
    server.use(
      http.post('/api/v1/change-requests/:id/cancel', () =>
        problem(409, 'invalid_state', 'It is merged already'),
      ),
    );
    const { user } = await show(update);
    await user.click(screen.getByRole('button', { name: 'Cancel change' }));
    const dialog = within(await screen.findByRole('dialog'));
    await user.click(dialog.getByRole('button', { name: 'Cancel change' }));
    expect(await dialog.findByText('It is merged already')).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Back' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Cancel change' }));
    const again = within(await screen.findByRole('dialog'));
    expect(again.queryByText('It is merged already')).toBeNull();
  });

  it('says that there is no such change', async () => {
    server.use(
      http.get('/api/v1/change-requests/:id', () => problem(404, 'not_found', 'No such change')),
    );
    renderRoutes(routes, `/changes/${creation.id}`);
    expect(await screen.findByText('Change not found')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Go to the changes' })).toBeVisible();
  });
});

describe('the banner of an instance', () => {
  const openChangeRequest = { id: creation.id, type: 'update', status: 'awaiting_approval' };

  function showInstance() {
    server.use(
      http.get('/api/v1/instances/:id', () =>
        HttpResponse.json({ ...redisInstance, openChangeRequest }),
      ),
      http.get('/api/v1/change-requests/:id', () =>
        HttpResponse.json({ ...update, permissions: { ...decidable, cancel: true } }),
      ),
    );
    return renderRoutes(routes, `/instances/${redisInstance.id}`);
  }

  it('lets an administrator decide', async () => {
    server.use(http.get('/api/v1/me', () => HttpResponse.json(administrator)));
    const sent = accept('approve', { ...update, status: 'merged' });
    const { user } = showInstance();
    const approve = await screen.findByRole('button', { name: 'Approve' });
    expect(screen.queryByRole('button', { name: 'Cancel change' })).toBeNull();
    await user.click(approve);
    const dialog = within(await screen.findByRole('dialog'));
    await user.type(dialog.getByRole('textbox'), 'Fine');
    await user.click(dialog.getByRole('button', { name: 'Approve' }));
    await waitFor(() => {
      expect(sent).toEqual([{ comment: 'Fine' }]);
    });
  });

  it('only informs everybody else', async () => {
    showInstance();
    expect(await screen.findByText(/is waiting for approval/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Approve' })).toBeNull();
  });
});
