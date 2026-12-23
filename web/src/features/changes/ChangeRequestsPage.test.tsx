import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { ChangeRequest } from '@/api/generated';
import { routes } from '@/app/router';
import { choose } from '@/test/choose';
import { productionEnvironment } from '@/test/fixtures/catalog';
import { creation } from '@/test/fixtures/changeRequest';
import { redisInstance } from '@/test/fixtures/instance';
import { administrator } from '@/test/fixtures/session';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const byGit: ChangeRequest = {
  ...creation,
  id: '01a2a330-0000-7000-8000-000000000202',
  type: 'update',
  status: 'applied',
  source: 'git',
  requestedBy: null,
  pullRequest: null,
  specAfter: redisInstance.desiredSpec && { ...redisInstance.desiredSpec, environment: 'old' },
};

const deletion: ChangeRequest = {
  ...creation,
  id: '01a2a330-0000-7000-8000-000000000203',
  type: 'delete',
  specBefore: redisInstance.desiredSpec,
};

/** Lists changes and records the queries of the page. Those of the navigation have one row. */
function list(items: ChangeRequest[], approvals = 0, total = items.length) {
  const queries: string[] = [];
  server.use(
    http.get('/api/v1/change-requests', ({ request }) => {
      const { searchParams, search } = new URL(request.url);
      if (searchParams.get('pageSize') === '1') {
        return HttpResponse.json({ items: [], page: 1, pageSize: 1, total: approvals });
      }
      queries.push(search);
      return HttpResponse.json({ items, page: 1, pageSize: 25, total });
    }),
  );
  return queries;
}

function asAdministrator() {
  server.use(http.get('/api/v1/me', () => HttpResponse.json(administrator)));
}

const usual = '?page=1&pageSize=25&sort=-createdAt';

describe('ChangeRequestsPage', () => {
  it('lists the changes', async () => {
    const queries = list([{ ...creation, specAfter: redisInstance.desiredSpec }, byGit, deletion]);
    renderRoutes(routes, '/changes');
    const [link] = await screen.findAllByRole('link', { name: 'orders-cache' });
    expect(link).toHaveAttribute('href', `/changes/${creation.id}`);
    const [, first, second, third] = screen.getAllByRole('row');
    for (const text of ['Creation', 'Awaiting approval', 'Devin Developer', '7']) {
      expect(first).toHaveTextContent(text);
    }
    await waitFor(() => {
      expect(first).toHaveTextContent('PROD · East US');
    });
    expect(second).toHaveTextContent('In Git');
    expect(second).toHaveTextContent('old');
    expect(third).toHaveTextContent('Deletion');
    expect(third).toHaveTextContent('East US');
    expect(queries).toEqual([usual]);
  });

  it('begins with the first page of another selection', async () => {
    const queries = list([creation], 0, 60);
    const { user } = renderRoutes(routes, '/changes?page=2');
    await screen.findByRole('link', { name: 'orders-cache' });
    expect(queries).toEqual([usual.replace('page=1', 'page=2')]);
    await user.click(screen.getByRole('switch', { name: 'Requested by me' }));
    await waitFor(() => {
      expect(queries.at(-1)).toBe(`${usual}&requestedByMe=true`);
    });
  });

  it('keeps the filters in the address', async () => {
    const queries = list([creation]);
    const { user, router } = renderRoutes(routes, '/changes');
    await screen.findByRole('link', { name: 'orders-cache' });
    await choose(user, screen.getByRole('combobox', { name: 'Environment' }), 'East US');
    await choose(user, screen.getByRole('combobox', { name: 'Team' }), 'Payments');
    await user.click(screen.getByRole('switch', { name: 'Requested by me' }));
    await user.click(screen.getByRole('combobox', { name: 'Status' }));
    await user.click(screen.getByRole('option', { name: 'Failed' }));
    const params = new URLSearchParams(router.state.location.search);
    expect(Object.fromEntries(params)).toEqual({
      status: 'failed',
      environment: productionEnvironment.id,
      team: redisInstance.team?.id,
      mine: 'only',
    });
    await waitFor(() => {
      expect(queries.at(-1)).toContain('requestedByMe=true');
    });
    expect(queries.at(-1)).toContain('status=failed');
    // Only administrators approve.
    expect(screen.queryByRole('switch', { name: 'Needs approval', hidden: true })).toBeNull();
  });

  it('says that there are no changes, or none that match', async () => {
    list([]);
    const { user } = renderRoutes(routes, '/changes');
    expect(await screen.findByText('No changes yet')).toBeVisible();
    await user.click(screen.getByRole('switch', { name: 'Requested by me' }));
    expect(await screen.findByText('No changes match these filters')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Show all changes' }));
    expect(await screen.findByText('No changes yet')).toBeVisible();
  });

  it('shows an administrator first what is waiting for them', async () => {
    asAdministrator();
    const queries = list([creation], 1);
    const { user } = renderRoutes(routes, '/changes');
    await screen.findByRole('link', { name: 'orders-cache' });
    const filter = screen.getByRole('switch', { name: 'Needs approval' });
    expect(filter).toBeChecked();
    expect(queries).toEqual([`${usual}&needsApproval=true`]);
    await user.click(filter);
    await waitFor(() => {
      expect(queries.at(-1)).toBe(usual);
    });
    expect(filter).not.toBeChecked();
  });

  it('still shows what needs approval after the last one is approved', async () => {
    asAdministrator();
    list([creation], 1);
    const { queryClient } = renderRoutes(routes, '/changes');
    await screen.findByRole('link', { name: 'orders-cache' });
    list([], 0);
    await queryClient.invalidateQueries();
    expect(await screen.findByText('Nothing is waiting for your approval')).toBeVisible();
    expect(screen.getByRole('switch', { name: 'Needs approval' })).toBeChecked();
  });

  it('shows an administrator everything if nothing is waiting', async () => {
    asAdministrator();
    const queries = list([creation], 0);
    renderRoutes(routes, '/changes');
    await screen.findByRole('link', { name: 'orders-cache' });
    expect(screen.getByRole('switch', { name: 'Needs approval' })).not.toBeChecked();
    expect(queries).toEqual([usual]);
  });

  it('shows the list even if the number of approvals is unknown', async () => {
    asAdministrator();
    server.use(
      http.get('/api/v1/change-requests', ({ request }) =>
        new URL(request.url).searchParams.get('pageSize') === '1'
          ? problem(403, 'forbidden', 'No')
          : HttpResponse.json({ items: [creation], page: 1, pageSize: 25, total: 1 }),
      ),
    );
    renderRoutes(routes, '/changes');
    expect(await screen.findByRole('link', { name: 'orders-cache' })).toBeVisible();
  });

  it('says that nothing is left to approve', async () => {
    asAdministrator();
    list([]);
    renderRoutes(routes, '/changes?approval=needed');
    const title = await screen.findByText('Nothing is waiting for your approval');
    expect(within(document.body).getAllByText(title.textContent)).toHaveLength(1);
  });
});
