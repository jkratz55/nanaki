import { createElement, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setEventStreamOpen } from '@/api/eventStream';
import type { Operation } from '@/api/generated';
import { createQueryClient } from '@/app/queryClient';
import { finishedRestart, restart } from '@/test/fixtures/operation';
import { problem } from '@/test/problem';
import { server } from '@/test/server';
import { useOperation } from './useOperation';

/** Longer than the pause between two requests. */
const pauseMs = 1_300;
const pause = () => new Promise((resolve) => setTimeout(resolve, pauseMs));

/** Follows an operation for which the Portal gives these answers, the last one again and again. */
function follow(...answers: (Operation | Response)[]) {
  const waits: (string | null)[] = [];
  server.use(
    http.get('/api/v1/operations/:id', ({ request }) => {
      waits.push(new URL(request.url).searchParams.get('wait'));
      const answer = answers.length > 1 ? answers.shift() : answers[0];
      return answer instanceof Response ? answer.clone() : HttpResponse.json(answer);
    }),
  );
  const queryClient = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  return { waits, ...renderHook(() => useOperation(restart.id), { wrapper }) };
}

describe('useOperation', () => {
  afterEach(() => {
    setEventStreamOpen(false);
  });

  it.each(['succeeded', 'failed', 'timed_out'] as const)(
    'asks again and again without the event stream, until it has %s',
    async (status) => {
      const finished = { ...finishedRestart, status };
      const { waits, result } = follow({ ...restart, status: 'running' }, finished);
      await waitFor(() => {
        expect(result.current.data?.status).toBe(status);
      });
      await pause();
      // The first answer comes at once, the second one when there is something new.
      expect(waits).toEqual([null, '20']);
    },
  );

  it('waits for the event stream if there is one', async () => {
    setEventStreamOpen(true);
    const { waits, result } = follow({ ...restart, status: 'running' });
    await waitFor(() => {
      expect(result.current.data?.status).toBe('running');
    });
    await pause();
    expect(waits).toEqual([null]);
    // An event has told that there is something new, so the answer comes at once.
    await result.current.refetch();
    expect(waits).toEqual([null, null]);
  });

  it('gives up if there is no such operation', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const { waits, result } = follow(problem(404, 'not_found', 'There is no such operation'));
    await waitFor(() => {
      expect(result.current.error).not.toBeNull();
    });
    await vi.advanceTimersByTimeAsync(60_000);
    expect(waits).toHaveLength(1);
  });

  it('tries again if the Portal cannot answer at the moment', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const unavailable = problem(503, 'cluster_offline', 'The cluster is not connected');
    const { result } = follow(unavailable, unavailable, finishedRestart);
    await vi.advanceTimersByTimeAsync(2_000);
    await waitFor(() => {
      expect(result.current.error).not.toBeNull();
    });
    await vi.advanceTimersByTimeAsync(6_000);
    await waitFor(() => {
      expect(result.current.data?.status).toBe('succeeded');
    });
  });
});
