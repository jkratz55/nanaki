import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { InstanceMetrics } from '@/api/generated';
import { routes } from '@/app/router';
import { giveChartsASize } from '@/test/chartSize';
import { redisInstance } from '@/test/fixtures/instance';
import { metrics } from '@/test/fixtures/operation';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

function show(search = '', answer: InstanceMetrics = metrics) {
  const requested: (string | null)[] = [];
  server.use(
    http.get('/api/v1/instances/:id/metrics', ({ request }) => {
      requested.push(new URL(request.url).searchParams.get('range'));
      return HttpResponse.json(answer);
    }),
  );
  const view = renderRoutes(routes, `/instances/${redisInstance.id}?tab=metrics${search}`);
  return { ...view, requested };
}

describe('MetricsTab', () => {
  beforeEach(giveChartsASize);

  it('shows charts with gaps, the availability first', async () => {
    const reachable = [0.2, 0.2, null, 0.1, 0.2];
    show('', { ...metrics, series: { ...metrics.series, reachable } });
    await screen.findByRole('figure', { name: 'Availability' });
    const figures = screen.getAllByRole('figure');
    expect(figures.map((figure) => figure.getAttribute('aria-label'))).toEqual([
      'Availability',
      'Memory',
      'Operations',
      'Connected clients',
      'Hit rate',
      'Keys',
      'Evictions and expirations',
      'Network',
      'CPU cores used',
      'Replication lag',
      'Rejected connections',
    ]);
    for (const figure of figures) {
      const lines = figure.querySelectorAll('path[data-series]');
      expect(lines.length).toBeGreaterThan(0);
      for (const line of lines) {
        expect(line.getAttribute('d')?.match(/M/g)).toHaveLength(2);
      }
    }
    const memory = screen.getByRole('figure', { name: 'Memory' });
    expect(within(memory).getByText('Limit for data')).toBeVisible();
    expect(memory.querySelectorAll('path[data-series="limit"]')).toHaveLength(1);
    const availability = within(screen.getByRole('figure', { name: 'Availability' }));
    expect(availability.getByText('100%')).toBeInTheDocument();
  });

  it('goes back as far as the address says', async () => {
    const { user, requested, router } = show('&range=24h');
    const ranges = within(await screen.findByRole('group', { name: 'Time range' }));
    expect(ranges.getByRole('button', { name: '24 hours' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    const scrollTo = vi.fn();
    vi.stubGlobal('scrollTo', scrollTo);
    await user.click(ranges.getByRole('button', { name: '7 days' }));
    await waitFor(() => {
      expect(requested).toEqual(['24h', '7d']);
    });
    expect(router.state.location.search).toBe('?tab=metrics&range=7d');
    expect(scrollTo).not.toHaveBeenCalled();
    // What is chosen stays chosen.
    await user.click(ranges.getByRole('button', { name: '7 days' }));
    expect(ranges.getByRole('button', { name: '7 days' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('shows the last hour if the address makes no sense', async () => {
    const { requested } = show('&range=1y');
    await screen.findByRole('figure', { name: 'Memory' });
    expect(requested).toEqual(['1h']);
  });

  it.each([
    [30, /is connected\.$/],
    [1800, /a new instance appears after up to 30 minutes\.$/],
  ])('says if nothing was measured in steps of %d seconds', async (stepSeconds, explanation) => {
    const series = Object.fromEntries(
      Object.keys(metrics.series).map((name) => [name, metrics.timestamps.map(() => null)]),
    ) as InstanceMetrics['series'];
    show('', { ...metrics, stepSeconds, series });
    expect(await screen.findByText('Nothing was measured in this time')).toBeVisible();
    expect(screen.getByText(explanation)).toBeVisible();
    expect(screen.queryByRole('figure')).toBeNull();
  });

  it('leads to Grafana', async () => {
    const grafana = 'https://grafana.example.com/d/1';
    server.use(
      http.get('/api/v1/instances/:id', () =>
        HttpResponse.json({ ...redisInstance, links: { ...redisInstance.links, grafana } }),
      ),
    );
    show();
    expect(await screen.findByRole('link', { name: 'Open in Grafana' })).toHaveAttribute(
      'href',
      grafana,
    );
  });
});
