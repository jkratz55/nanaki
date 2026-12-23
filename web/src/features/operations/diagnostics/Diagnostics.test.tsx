import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import type { InstanceDetail, Operation } from '@/api/generated';
import { routes } from '@/app/router';
import { choose } from '@/test/choose';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { diagnosticOf } from '@/test/fixtures/operation';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const ping = diagnosticOf({
  kind: 'ping',
  collectedAt: '2026-07-30T14:05:00Z',
  pod: null,
  data: {
    pods: [{ pod: 'orders-cache-0', role: 'master', reachable: true, latencyMicros: 250 }],
  },
});

async function show(search = '', instance: InstanceDetail = redisInstance, operation = ping) {
  const sent: unknown[] = [];
  let isDone = false;
  server.use(
    http.get('/api/v1/instances/:id', () => HttpResponse.json(instance)),
    http.post('/api/v1/instances/:id/operations', async ({ request }) => {
      sent.push(await request.json());
      const started: Operation = { ...operation, status: 'queued', result: null };
      return HttpResponse.json(started, { status: 202 });
    }),
    http.get('/api/v1/operations/:id', () => {
      const answer = isDone ? operation : { ...operation, status: 'running', result: null };
      isDone = true;
      return HttpResponse.json(answer);
    }),
  );
  const view = renderRoutes(routes, `/instances/${instance.id}?tab=diagnostics${search}`);
  await screen.findByRole('navigation', { name: 'Diagnostics' });
  return { ...view, sent };
}

const list = () => within(screen.getByRole('navigation', { name: 'Diagnostics' }));
const form = () => within(screen.getByRole('form', { name: 'Diagnostic' }));

describe('Diagnostics', () => {
  it('runs a diagnostic and shows what it has found', async () => {
    const { user, sent, router } = await show();
    expect(screen.getByRole('region', { name: 'Info' })).toBeVisible();
    await user.click(list().getByRole('button', { name: 'Ping' }));
    expect(form().queryByRole('combobox')).toBeNull();
    const scrollTo = vi.fn();
    vi.stubGlobal('scrollTo', scrollTo);
    await user.click(form().getByRole('button', { name: 'Run' }));
    expect(await screen.findByRole('progressbar', { name: 'In progress' })).toBeVisible();
    const result = within(await screen.findByRole('region', { name: 'Result' }));
    expect(
      result.getByRole('row', { name: 'orders-cache-0 master Answers 0.25 ms' }),
    ).toBeVisible();
    expect(sent).toEqual([{ kind: 'diagnostic', params: { diagnostic: 'ping' } }]);
    expect(router.state.location.search).toBe(
      `?tab=diagnostics&diagnostic=ping&operation=${ping.id}`,
    );

    expect(scrollTo).not.toHaveBeenCalled(); // It would take the user away from the result.

    // The result is still there after looking at something else.
    await user.click(list().getByRole('button', { name: 'Info' }));
    expect(screen.queryByRole('region', { name: 'Result' })).toBeNull();
    await user.click(list().getByRole('button', { name: 'Ping' }));
    expect(screen.getByRole('region', { name: 'Result' })).toBeVisible();
  });

  it('shows a result that the address names', async () => {
    await show(`&diagnostic=ping&operation=${ping.id}`);
    expect(await screen.findByRole('region', { name: 'Result' })).toHaveTextContent(/^Collected/);
  });

  it('does not show the result of another instance', async () => {
    await show(`&operation=${ping.id}`, dragonflyInstance);
    expect(await screen.findByText('This result is about another instance.')).toBeVisible();
    expect(screen.queryByRole('region', { name: 'Result' })).toBeNull();
  });

  it('says why nothing was found', async () => {
    const failed = { ...ping, status: 'failed', result: null, errorMessage: 'No answer' } as const;
    await show(`&diagnostic=ping&operation=${ping.id}`, redisInstance, failed);
    expect(await screen.findByRole('alert')).toHaveTextContent('No answer');
  });

  it('asks for the log of one pod', async () => {
    const { user, sent } = await show('&diagnostic=logs');
    await choose(user, form().getByRole('combobox', { name: 'Pod' }), 'orders-cache-haproxy-x');
    await user.type(form().getByRole('textbox', { name: 'Container (optional)' }), 'haproxy');
    const lines = form().getByRole('spinbutton', { name: 'Lines' });
    await user.clear(lines);
    expect(form().getByRole('button', { name: 'Run' })).toBeDisabled();
    expect(form().getByText('From 1 to 1000')).toBeVisible();
    await user.type(lines, '10');
    await user.click(form().getByRole('checkbox', { name: 'Before the last restart' }));
    await user.click(form().getByRole('button', { name: 'Run' }));
    await waitFor(() => {
      expect(sent).toEqual([
        {
          kind: 'diagnostic',
          params: {
            diagnostic: 'logs',
            pod: 'orders-cache-haproxy-x',
            container: 'haproxy',
            tailLines: 10,
            previous: true,
          },
        },
      ]);
    });
  });

  it('asks the master unless the user chooses a pod, but never a proxy', async () => {
    const { user } = await show('&diagnostic=slowlog');
    const pod = form().getByRole('combobox', { name: 'Pod' });
    expect(pod).toHaveTextContent('The master');
    await user.click(pod);
    const options = within(screen.getByRole('listbox')).getAllByRole('option');
    expect(options.map(({ textContent }) => textContent)).toEqual([
      'The master',
      'orders-cache-0 (master)',
      'orders-cache-1 (replica)',
    ]);
    // Every diagnostic begins with the master.
    await user.click(screen.getByRole('option', { name: /^orders-cache-1/ }));
    expect(pod).toHaveTextContent('orders-cache-1');
    await user.click(list().getByRole('button', { name: 'Clients' }));
    expect(form().getByRole('combobox', { name: 'Pod' })).toHaveTextContent('The master');
  });

  it('explains what Dragonfly does not have', async () => {
    await show('&diagnostic=sentinel', dragonflyInstance);
    expect(list().queryByRole('button', { name: 'Sentinel' })).toBeNull();
    const latency = list().getByRole('button', { name: /^Latency/ });
    expect(latency).toHaveAttribute('aria-disabled', 'true');
    expect(latency).toHaveTextContent('LATENCYSTATS');
    expect(screen.getByRole('region', { name: 'Info' })).toBeVisible();
  });

  it('cannot be run in every state', async () => {
    const permissions = { ...redisInstance.permissions, operate: false };
    await show('', { ...redisInstance, permissions });
    expect(screen.getByText(/^Diagnostics cannot be run/)).toBeVisible();
    expect(form().getByRole('button', { name: 'Run' })).toBeDisabled();
  });

  it('says why one cannot be started', async () => {
    const { user } = await show();
    server.use(
      http.post('/api/v1/instances/:id/operations', () =>
        problem(503, 'cluster_offline', 'The cluster is not connected'),
      ),
    );
    await user.click(form().getByRole('button', { name: 'Run' }));
    expect(await screen.findByText(/The cluster is not connected/)).toBeVisible();
  });

  it('has a history', async () => {
    const requests: string[] = [];
    const { user, router } = await show();
    server.use(
      http.get('/api/v1/instances/:id/operations', ({ request }) => {
        requests.push(new URL(request.url).search);
        return HttpResponse.json({ items: [ping], page: 1, pageSize: 50, total: 1 });
      }),
    );
    await user.click(screen.getByRole('button', { name: 'History' }));
    const drawer = within(await screen.findByRole('dialog', { name: 'Latest diagnostics' }));
    await user.click(
      await drawer.findByRole('button', { name: /^Ping.*Dana Developer.*Succeeded/ }),
    );
    expect(await screen.findByRole('region', { name: 'Result' })).toBeInTheDocument();
    expect(requests).toEqual(['?kind=diagnostic&pageSize=50']);
    expect(router.state.location.search).toContain(`diagnostic=ping&operation=${ping.id}`);
  });

  it('has an empty history at first', async () => {
    const { user } = await show();
    await user.click(screen.getByRole('button', { name: 'History' }));
    const drawer = within(await screen.findByRole('dialog', { name: 'Latest diagnostics' }));
    expect(await drawer.findByText(/^Nobody has looked/)).toBeVisible();
    // Above the bar of the application, which would hide the title.
    expect(screen.getByRole('presentation')).toHaveStyle({ zIndex: 1300 });
    await user.click(drawer.getByRole('button', { name: 'Close' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
  });
});
