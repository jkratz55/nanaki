import { createElement, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { createQueryClient } from '@/app/queryClient';
import { redisInstance } from '@/test/fixtures/instance';
import { metrics } from '@/test/fixtures/operation';
import { server } from '@/test/server';
import type { MetricsRange } from '../detail/metrics/ranges';
import { useInstanceMetrics } from './useInstanceMetrics';

describe('useInstanceMetrics', () => {
  it.each<[MetricsRange, number]>([
    ['1h', 30],
    ['6h', 300],
    ['7d', 300],
  ])('refreshes %s every %d seconds', async (range, seconds) => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] });
    let requests = 0;
    server.use(
      http.get('/api/v1/instances/:id/metrics', () => {
        requests += 1;
        return HttpResponse.json(metrics);
      }),
    );
    const client = createQueryClient();
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client }, children);
    const { unmount } = renderHook(() => useInstanceMetrics(redisInstance.id, range), { wrapper });
    const settle = async () => {
      await vi.waitFor(() => {
        expect(client.isFetching()).toBe(0);
      });
    };
    await settle();
    await act(() => vi.advanceTimersByTimeAsync(seconds * 1000 - 500));
    await settle();
    expect(requests).toBe(1);
    await act(() => vi.advanceTimersByTimeAsync(1_000));
    await settle();
    expect(requests).toBe(2);
    unmount();
  });
});
