import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { InstanceSummary } from '@/api/generated';
import { routes } from '@/app/router';
import { creation } from '@/test/fixtures/changeRequest';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

describe('InstancesPage', () => {
  let queries: string[];
  let items: InstanceSummary[];
  let total: number;

  beforeEach(() => {
    queries = [];
    items = [redisInstance, dragonflyInstance];
    total = 30;
    server.use(
      http.get('/api/v1/instances', ({ request }) => {
        queries.push(decodeURIComponent(new URL(request.url).search));
        return HttpResponse.json({ items, page: 1, pageSize: 25, total });
      }),
    );
  });

  async function show(address = '/instances') {
    const view = renderRoutes(routes, address);
    await waitFor(() => {
      expect(queries).not.toHaveLength(0);
    });
    return view;
  }

  const rowOf = async (name: string) =>
    within(await screen.findByRole('row', { name: new RegExp(name) }));

  it('shows what is important about each instance', async () => {
    items = [
      {
        ...redisInstance,
        status: 'updating',
        readyReplicas: 2,
        openChangeRequest: { id: creation.id, type: 'update', status: 'awaiting_approval' },
      },
      {
        ...dragonflyInstance,
        stale: true,
        cluster: { ...dragonflyInstance.cluster, connected: false },
      },
    ];
    await show();
    const orders = await rowOf('orders-cache');
    expect(orders.getByRole('link', { name: 'orders-cache' })).toHaveAttribute(
      'href',
      `/instances/${redisInstance.id}`,
    );
    for (const text of ['Updating', 'PROD · East US', 'Payments', '8.2.1', '1.5 GiB', '2/3']) {
      expect(orders.getByText(text)).toBeInTheDocument();
    }
    expect(orders.getByRole('link', { name: 'Awaiting approval' })).toHaveAttribute(
      'href',
      `/changes/${creation.id}`,
    );
    expect(orders.queryByText('Unmanaged')).toBeNull();
    expect(orders.queryByText('Cluster offline')).toBeNull();
    const sessions = await rowOf('sessions');
    for (const text of ['Unmanaged', 'Cluster offline', 'aks-prod', '512 MiB']) {
      expect(sessions.getByText(text)).toBeInTheDocument();
    }
  });

  it('searches when the user pauses, from the first page', async () => {
    const { router, user } = await show('/instances?page=2&engine=redis');
    await user.type(await screen.findByRole('searchbox', { name: 'Search by name' }), 'orders');
    await waitFor(() => {
      expect(queries.at(-1)).toBe('?page=1&pageSize=25&sort=name&q=orders&engine=redis');
    });
    expect(router.state.location.search).toBe('?q=orders&engine=redis');
    expect(queries).toHaveLength(2);
  });

  it('filters by what the user chooses', async () => {
    const { router, user } = await show();
    const choose = async (field: string, option: string) => {
      await user.click(await screen.findByRole('combobox', { name: field }));
      await user.click(await screen.findByRole('option', { name: option }));
    };
    await choose('Engine', 'Dragonfly');
    await choose('Environment', 'East US');
    await choose('Team', 'Payments');
    await user.click(screen.getByRole('switch', { name: 'Show unmanaged' }));
    await user.click(screen.getByRole('switch', { name: 'Show deleted' }));
    await choose('Status', 'Ready');
    await user.click(screen.getByRole('option', { name: 'Deleted' }));
    const query = new URLSearchParams(router.state.location.search);
    expect(Object.fromEntries(query)).toEqual({
      engine: 'dragonfly',
      environment: redisInstance.environment?.id,
      team: redisInstance.team?.id,
      unmanaged: 'hide',
      deleted: 'show',
      status: 'deleted',
    });
    expect(query.getAll('status')).toEqual(['ready', 'deleted']);
    await waitFor(() => {
      expect(queries.at(-1)).toMatch(/managed=true&includeDeleted=true$/);
    });
    await user.keyboard('{Escape}');
    await choose('Engine', 'All');
    expect(router.state.location.search).not.toContain('engine');
  });

  it('shows the filters of the address', async () => {
    await show(`/instances?q=ord&team=${redisInstance.team?.id}&status=ready&status=failed`);
    expect(screen.getByRole('searchbox')).toHaveValue('ord');
    await waitFor(() => {
      expect(screen.getByRole('combobox', { name: 'Team' })).toHaveTextContent('Payments');
    });
    expect(screen.getByRole('combobox', { name: 'Status' })).toHaveTextContent('Ready, Failed');
    expect(queries[0]).toContain('q=ord');
  });

  it('sorts by the column that the user clicks', async () => {
    const { router, user } = await show();
    await screen.findByRole('link', { name: 'sessions' });
    await user.click(screen.getByText('Memory'));
    await waitFor(() => {
      expect(queries.at(-1)).toContain('sort=memoryMb');
    });
    await user.click(screen.getByText('Memory'));
    expect(router.state.location.search).toBe('?sort=-memoryMb');
  });

  it('leads to the first instance if there is none', async () => {
    items = [];
    total = 0;
    await show();
    expect(await screen.findByText('No instances yet')).toBeVisible();
    const page = within(screen.getByRole('main'));
    expect(page.getByRole('link', { name: 'Provision' })).toHaveAttribute('href', '/instances/new');
  });

  it('offers to clear the filters if they match nothing', async () => {
    items = [];
    total = 0;
    const { router, user } = await show('/instances?q=x&engine=redis&unmanaged=hide');
    expect(await screen.findByText('No instances match these filters')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Clear filters' }));
    expect(router.state.location.search).toBe('');
    expect(screen.getByRole('searchbox')).toHaveValue('');
    expect(await screen.findByText('No instances yet')).toBeVisible();
  });

  it('opens the page that the address names', async () => {
    total = 60;
    const { router } = await show('/instances?page=2');
    expect(await screen.findByText('26–50 of 60')).toBeVisible();
    expect(router.state.location.search).toBe('?page=2');
    expect(queries).toEqual(['?page=2&pageSize=25&sort=name']);
  });

  it('goes to the last page if the one in the address does not exist', async () => {
    total = 30;
    const { router } = await show('/instances?page=9&engine=redis');
    await waitFor(() => {
      expect(router.state.location.search).toBe('?engine=redis&page=2');
    });
  });

  it('says what went wrong, and keeps the filters', async () => {
    server.use(
      http.get('/api/v1/instances', () => problem(400, 'bad_request', 'The filter is wrong')),
    );
    renderRoutes(routes, '/instances');
    expect(await screen.findByRole('alert')).toHaveTextContent('The filter is wrong');
    expect(screen.getByRole('searchbox')).toBeVisible();
  });
});
