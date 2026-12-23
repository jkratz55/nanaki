import { act, screen, waitFor, within } from '@testing-library/react';
import { delay, http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import type { Activity, InstanceDetail } from '@/api/generated';
import { routes } from '@/app/router';
import { downloadText } from '@/lib/downloadText';
import { FakeEventSource } from '@/test/FakeEventSource';
import { creation } from '@/test/fixtures/changeRequest';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

vi.mock('@/lib/downloadText', () => ({ downloadText: vi.fn() }));

async function show(instance: InstanceDetail, search = '') {
  server.use(http.get(`/api/v1/instances/${instance.id}`, () => HttpResponse.json(instance)));
  const view = renderRoutes(routes, `/instances/${instance.id}${search}`);
  await screen.findByRole('heading', { level: 1, name: instance.name });
  return view;
}

const card = (name: string) => within(screen.getByRole('region', { name }));

describe('InstanceDetailPage', () => {
  it('has the shape of the page while it is loading', async () => {
    server.use(http.get('/api/v1/instances/:id', () => delay('infinite')));
    renderRoutes(routes, `/instances/${redisInstance.id}`);
    expect(await screen.findByRole('status', { name: 'Loading the instance' })).toBeVisible();
  });

  it('says that there is no such instance', async () => {
    renderRoutes(routes, '/instances/01a2a330-0000-7000-8000-00000000dead');
    expect(await screen.findByText('Instance not found')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Go to the instances' })).toBeVisible();
  });

  it('offers to try again after another error', async () => {
    server.use(
      http.get('/api/v1/instances/:id', () => problem(403, 'forbidden', 'Not for you'), {
        once: true,
      }),
    );
    const { user } = renderRoutes(routes, `/instances/${redisInstance.id}`);
    expect(await screen.findByRole('alert')).toHaveTextContent('Not for you');
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent('orders-cache');
  });

  it('says which instance it is and how it is', async () => {
    const { user } = await show({
      ...redisInstance,
      stale: true,
      cluster: { ...redisInstance.cluster, disconnectedAt: '2026-07-30T14:06:00Z' },
      links: { ...redisInstance.links, grafana: 'https://grafana.example.com/d/1' },
    });
    const header = within(screen.getByRole('article').querySelector('header') ?? document.body);
    for (const text of ['Redis', 'Ready', 'Cluster offline', 'PROD · East US', 'Payments']) {
      expect(header.getByText(text)).toBeVisible();
    }
    expect(header.queryByText('Unmanaged')).toBeNull();
    await user.click(header.getByRole('button', { name: 'More actions' }));
    expect(screen.getByRole('menuitem', { name: 'Open in Grafana' })).toHaveAttribute(
      'href',
      'https://grafana.example.com/d/1',
    );
    expect(document.title).toBe('orders-cache · Nanaki');
  });

  it('tells how to connect', async () => {
    const { user } = await show(redisInstance);
    const connection = card('Connection');
    expect(connection.getByLabelText('Primary')).toHaveValue('orders-cache.redis.svc:6379');
    expect(connection.getByLabelText('Read-only')).toHaveValue('orders-cache.redis.svc:6380');
    expect(connection.getByText(/^TLS, .* until 2027-07-30 14:00:00 UTC$/)).toBeVisible();
    expect(connection.getByText('redis-orders-cache')).toBeVisible();
    expect(connection.getByText('Up to date')).toBeVisible();
    expect(connection.getByRole('region', { name: 'URL' })).toHaveTextContent('<password>');
    await user.click(connection.getByRole('button', { name: 'Download CA certificate' }));
    expect(downloadText).toHaveBeenCalledWith(
      'orders-cache-ca.crt',
      redisInstance.connection.caPem,
    );
  });

  it('says why the Key Vault is behind, and that there are no addresses yet', async () => {
    const { connection } = redisInstance;
    const keyVault = { ...connection.keyVault, synced: false, message: 'Access denied' };
    const { unmount } = await show({ ...redisInstance, connection: { ...connection, keyVault } });
    expect(screen.getByText('Not up to date. Access denied')).toBeVisible();
    unmount();
    await show({ ...redisInstance, connection: { ...connection, primary: null } });
    expect(card('Connection').getByText(/addresses are known once/)).toBeVisible();
  });

  it('shows how to find the master of a release without a proxy', async () => {
    await show({
      ...redisInstance,
      connection: {
        ...redisInstance.connection,
        primary: null,
        readOnly: null,
        sentinel: { host: 'legacy.redis.svc', port: 26379, masterGroup: 'mymaster' },
      },
    });
    expect(screen.getByLabelText('Sentinel')).toHaveValue('legacy.redis.svc:26379');
    expect(screen.getByLabelText('Master group')).toHaveValue('mymaster');
    expect(screen.queryByRole('region', { name: 'URL' })).toBeNull();
  });

  it('fetches the password only when asked, and keeps it out of the cache', async () => {
    let reveals = 0;
    server.use(
      http.post(`/api/v1/instances/${redisInstance.id}/credentials/reveal`, () => {
        reveals++;
        return HttpResponse.json({ username: 'default', password: 'open', passwordVersion: 2 });
      }),
    );
    const { user, queryClient } = await show(redisInstance);
    const credentials = card('Credentials');
    expect(credentials.getByText('Reveals are recorded in the audit log.')).toBeVisible();
    expect(reveals).toBe(0);
    await user.click(credentials.getByRole('button', { name: 'Show password' }));
    await waitFor(() => {
      expect(credentials.getByLabelText('Password')).toHaveValue('open');
    });
    const cached = [
      ...queryClient.getQueryCache().getAll(),
      ...queryClient.getMutationCache().getAll(),
    ];
    expect(JSON.stringify(cached.map(({ state }) => state))).not.toContain('open"');
  });

  it('does not show the password of one instance as that of another', async () => {
    const other = { ...redisInstance, id: dragonflyInstance.id, name: 'carts' };
    server.use(
      http.get(`/api/v1/instances/${other.id}`, () => HttpResponse.json(other)),
      http.post('/api/v1/instances/:id/credentials/reveal', () =>
        HttpResponse.json({ username: 'default', password: 'open', passwordVersion: 2 }),
      ),
    );
    const { user, router } = await show(redisInstance);
    const visit = async ({ id, name }: InstanceDetail) => {
      await act(() => router.navigate(`/instances/${id}`));
      await screen.findByRole('heading', { level: 1, name });
    };
    await visit(other); // From now on, both are in the cache.
    await user.click(screen.getByRole('button', { name: 'Show password' }));
    expect(await screen.findByDisplayValue('open')).toBeVisible();
    await visit(redisInstance);
    expect(screen.queryByDisplayValue('open')).toBeNull();
  });

  it('says why there is no password to show', async () => {
    const { unmount } = await show(dragonflyInstance);
    expect(card('Credentials').getByText(/does not ask for a password/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Show password' })).toBeNull();
    unmount();
    await show({
      ...redisInstance,
      status: 'missing',
      permissions: { ...redisInstance.permissions, revealCredentials: false },
    });
    expect(card('Credentials').getByText(/cannot be shown in the current state/)).toBeVisible();
  });

  it('shows the resources of each engine', async () => {
    const { unmount } = await show(redisInstance);
    expect(card('Resources').getByText('1.5 GiB')).toBeVisible();
    expect(card('Resources').getByText('4 GiB')).toBeVisible();
    expect(card('Resources').getByText('CC-4411 · Payments Platform')).toBeVisible();
    expect(card('Resources').queryByText('Shards')).toBeNull();
    unmount();
    await show(dragonflyInstance);
    expect(card('Resources').getByText('Shards')).toBeVisible();
    expect(card('Resources').getByText('On shutdown only, 1 GiB per pod')).toBeVisible();
    expect(card('Resources').getByText('Off')).toBeVisible();
  });

  it('lists the pods by component, and how far their replacement is', async () => {
    const broken = { ready: false, upToDate: false, waitingReason: 'CrashLoopBackOff', node: '' };
    await show({
      ...redisInstance,
      rollout: { ...redisInstance.rollout, inProgress: true, step: 'WaitingForPod', message: '' },
      pods: redisInstance.pods.map((pod) => (pod.role === 'replica' ? { ...pod, ...broken } : pod)),
    });
    const rows = card('Pods')
      .getAllByRole('row')
      .map((row) => row.textContent);
    expect(rows[1]).toBe('Redis1 of 2 ready');
    expect(rows[2]).toContain('orders-cache-0MasterReady0node-a');
    expect(rows[3]).toContain(
      'orders-cache-1ReplicaNot readyTo be replacedCrashLoopBackOff0Not assigned',
    );
    expect(rows[4]).toBe('HAProxy1 of 1 ready');
    expect(card('Pods').getByText('Replacing pods: Waiting for pod')).toBeVisible();
    expect(card('Pods').getByRole('progressbar', { name: 'Replacing pods' })).toBeVisible();
  });

  it('explains the status', async () => {
    const unmet = {
      type: 'Available',
      status: 'False',
      reason: 'NoMaster',
      message: 'None',
    } as const;
    await show({
      ...redisInstance,
      conditions: redisInstance.conditions.flatMap((met) => [
        met,
        { ...met, ...unmet },
        { ...met, type: 'Ready', reason: 'Ready' },
      ]),
    });
    const items = card('Status').getAllByRole('listitem');
    expect(items.map((item) => item.textContent)).toEqual([
      expect.stringMatching(/^YesRollout complete · .*All pods updated$/),
      expect.stringMatching(/^NoAvailable · .*No master: None$/),
      expect.stringMatching(/^YesReady · .* ago$/),
    ]);
  });

  it('shows the way to a new instance until it is ready', async () => {
    const queries: string[] = [];
    server.use(
      http.get('/api/v1/change-requests', ({ request }) => {
        const { searchParams } = new URL(request.url);
        if (searchParams.has('instanceId')) {
          queries.push(searchParams.toString());
        }
        return HttpResponse.json({ items: [creation], page: 1, pageSize: 1, total: 1 });
      }),
    );
    const { unmount } = await show({
      ...redisInstance,
      status: 'requested',
      firstReadyAt: null,
      observedAt: null,
      openChangeRequest: { id: creation.id, type: 'create', status: 'awaiting_approval' },
      links: { ...redisInstance.links, pullRequest: 'https://git.example.com/pull-requests/7' },
      connection: { ...redisInstance.connection, authEnabled: false },
      permissions: { ...redisInstance.permissions, revealCredentials: false },
    });
    const steps = within(await screen.findByLabelText('Steps until the instance is ready'));
    expect(steps.getByText('Approved')).toBeVisible();
    expect(steps.getByText(/An administrator has to approve it/)).toBeVisible();
    expect(queries).toEqual([`instanceId=${redisInstance.id}&sort=createdAt&pageSize=1`]);
    expect(screen.getByText(/^The creation of this instance is waiting/)).toBeVisible();
    const change = screen.getByRole('link', { name: 'Show the change' });
    expect(change).toHaveAttribute('href', `/changes/${creation.id}`);
    expect(change).not.toHaveAttribute('target');
    const pullRequest = screen.getByRole('link', { name: 'Pull request' });
    expect(pullRequest).toHaveAttribute('href', 'https://git.example.com/pull-requests/7');
    expect(pullRequest).toHaveAttribute('target', '_blank');
    // Whether it has a password is not known before it is in the cluster.
    expect(card('Credentials').getByText(/cannot be shown in the current state/)).toBeVisible();
    unmount();
    await show(redisInstance);
    expect(screen.queryByRole('region', { name: 'Provisioning' })).toBeNull();
  });

  it('does not take a later change for the creation', async () => {
    const update = { ...creation, type: 'update' };
    server.use(
      http.get('/api/v1/change-requests', () =>
        HttpResponse.json({ items: [update], page: 1, pageSize: 1, total: 1 }),
      ),
    );
    await show({ ...redisInstance, firstReadyAt: null });
    expect(await screen.findByText('Added to the fleet repository')).toBeVisible();
    expect(screen.queryByText('Requested')).toBeNull();
  });

  it('has no such way for an instance that was there before', async () => {
    await show(dragonflyInstance);
    expect(screen.queryByRole('region', { name: 'Provisioning' })).toBeNull();
    expect(screen.getByText('Unmanaged')).toBeVisible();
  });

  it('follows what happens', async () => {
    await show(redisInstance);
    const changed = { ...redisInstance, stale: true };
    server.use(http.get(`/api/v1/instances/${redisInstance.id}`, () => HttpResponse.json(changed)));
    FakeEventSource.latest.send('cluster.updated', redisInstance.cluster.id);
    expect(await screen.findByText('Cluster offline', {}, { timeout: 2_000 })).toBeVisible();
  });

  describe('Activity', () => {
    const actor = { email: 'dev@example.com', name: 'Devin Developer' };
    const at = '2026-07-30T14:05:00Z';
    const items: Activity[] = [
      { type: 'operation', at, actor, summary: 'Restarted', ref: { id: 'o1' } },
      { type: 'change_request', at, actor, summary: 'Creation, applied', ref: { id: 'c1' } },
      { type: 'audit', at, actor, summary: 'Password revealed', ref: { id: 'a1' } },
    ];

    it('is a tab that the address names', async () => {
      const { user, router } = await show(redisInstance);
      expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('Overview');
      await user.click(screen.getByRole('tab', { name: 'Activity' }));
      expect(router.state.location.search).toBe('?tab=activity');
      expect(await screen.findByText('Nothing has happened yet')).toBeVisible();
      expect(screen.getByRole('tabpanel', { name: 'Activity' })).toBeVisible();
      expect(screen.queryByRole('region', { name: 'Status' })).toBeNull();
    });

    it('lists what has happened, page by page', async () => {
      const pages: (string | null)[] = [];
      server.use(
        http.get('/api/v1/instances/:id/activity', ({ request }) => {
          pages.push(new URL(request.url).searchParams.get('page'));
          return HttpResponse.json({ items, page: 1, pageSize: 25, total: 26 });
        }),
      );
      const { user } = await show(redisInstance, '?tab=activity');
      const entries = within(await screen.findByRole('list', { name: 'Activity' }));
      expect(entries.getAllByRole('listitem')).toHaveLength(3);
      expect(entries.getAllByText('Devin Developer')).toHaveLength(3);
      expect(entries.getByRole('link', { name: 'Creation, applied' })).toHaveAttribute(
        'href',
        '/changes/c1',
      );
      expect(entries.queryByRole('link', { name: 'Restarted' })).toBeNull();
      expect(entries.getByTitle('Access')).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Go to page 2' }));
      await waitFor(() => {
        expect(pages).toEqual(['1', '2']);
      });
    });
  });
});
