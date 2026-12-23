import { QueryClient, QueryObserver, type QueryKey } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { isEventStreamOpen } from '@/api/eventStream';
import { queryKeys } from '@/api/queryKeys';
import { FakeEventSource } from '@/test/FakeEventSource';
import { followEvents } from './followEvents';

const { instances, changes, operations, clusters, session } = queryKeys;

const shown = {
  session,
  instanceList: [...instances.lists, { page: 1 }],
  instanceA: instances.detail('a'),
  instanceB: instances.detail('b'),
  activityA: [...instances.activities, 'a'],
  changeList: changes.list({ needsApproval: true }),
  changeA: changes.detail('a'),
  operationList: [...operations.lists, 'a'],
  operationA: operations.detail('a'),
  clusterList: clusters.lists,
  clusterA: clusters.detail('a'),
  teams: ['teams'],
} satisfies Record<string, QueryKey>;

/** Longer than events are collected. */
const soon = 600;

describe('followEvents', () => {
  let queryClient: QueryClient;
  let fetched: string[];
  let stop: () => void;
  let visibility: DocumentVisibilityState;

  beforeEach(async () => {
    vi.useFakeTimers();
    visibility = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    queryClient = new QueryClient();
    fetched = [];
    for (const [name, queryKey] of Object.entries(shown)) {
      const queryFn = () => {
        fetched.push(name);
        return name;
      };
      new QueryObserver(queryClient, { queryKey, queryFn, staleTime: Infinity }).subscribe(vi.fn());
    }
    await vi.advanceTimersByTimeAsync(0);
    fetched = [];
    stop = followEvents(queryClient);
  });

  afterEach(() => {
    stop();
    queryClient.clear();
  });

  /** Returns what is fetched again within a time, in alphabetical order. */
  async function fetchedWithin(ms: number): Promise<string[]> {
    fetched = [];
    await vi.advanceTimersByTimeAsync(ms);
    return fetched.toSorted();
  }

  it.each([
    ['instance.updated', ['instanceA', 'instanceList']],
    [
      'change_request.updated',
      ['activityA', 'changeA', 'changeList', 'instanceA', 'instanceB', 'instanceList'],
    ],
    ['operation.updated', ['activityA', 'instanceA', 'instanceB', 'operationA', 'operationList']],
    ['cluster.updated', ['clusterA', 'clusterList', 'instanceA', 'instanceB', 'instanceList']],
    ['resync', Object.keys(shown).toSorted()],
    ['something.new', []],
  ])('fetches again what %s makes outdated', async (type, expected) => {
    FakeEventSource.latest.open();
    FakeEventSource.latest.send(type, type === 'resync' ? '' : 'a');
    expect(await fetchedWithin(soon)).toEqual(expected);
  });

  it('uses the event stream of the Portal', () => {
    expect(FakeEventSource.latest.url).toBe('/api/v1/events');
  });

  it('fetches everything once for many events at the same time', async () => {
    FakeEventSource.latest.open();
    for (const id of ['a', 'b', 'a']) {
      FakeEventSource.latest.send('instance.updated', id);
    }
    expect(await fetchedWithin(soon)).toEqual(['instanceA', 'instanceB', 'instanceList']);
    FakeEventSource.latest.send('instance.updated', 'b');
    expect(await fetchedWithin(soon)).toEqual(['instanceB', 'instanceList']);
  });

  it('sends no requests from the background, but remembers what is outdated', async () => {
    FakeEventSource.latest.open();
    visibility = 'hidden';
    FakeEventSource.latest.send('instance.updated', 'a');
    expect(await fetchedWithin(soon)).toEqual([]);
    expect(queryClient.getQueryState(shown.instanceA)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(shown.instanceB)?.isInvalidated).toBe(false);
    FakeEventSource.latest.interrupt();
    expect(await fetchedWithin(60_000)).toEqual([]);
  });

  it('tells others whether there is a stream', () => {
    expect(isEventStreamOpen()).toBe(false);
    FakeEventSource.latest.open();
    expect(isEventStreamOpen()).toBe(true);
    FakeEventSource.latest.interrupt();
    expect(isEventStreamOpen()).toBe(false);
    FakeEventSource.latest.open();
    stop();
    expect(isEventStreamOpen()).toBe(false);
  });

  it('does not fetch anything because the stream has begun', async () => {
    FakeEventSource.latest.open();
    expect(await fetchedWithin(60_000)).toEqual([]);
  });

  it('looks for changes itself while there is no stream, and catches up afterwards', async () => {
    FakeEventSource.latest.open();
    FakeEventSource.latest.interrupt();
    expect(await fetchedWithin(14_000)).toEqual([]);
    const live = Object.keys(shown).filter((name) => name !== 'session' && name !== 'teams');
    expect(await fetchedWithin(2_000)).toEqual(live.toSorted());
    expect(FakeEventSource.opened).toHaveLength(1); // The browser connects again by itself.
    FakeEventSource.latest.open();
    expect(await fetchedWithin(soon)).toEqual(Object.keys(shown).toSorted());
    expect(await fetchedWithin(60_000)).toEqual([]);
  });

  it('looks for changes itself if there is no stream from the beginning', async () => {
    expect(await fetchedWithin(16_000)).toContain('instanceList');
  });

  it('finds out whether the session has ended, and opens the stream less and less often', async () => {
    for (const seconds of [5, 10, 20, 40, 60, 60]) {
      const count = FakeEventSource.opened.length;
      fetched = [];
      FakeEventSource.latest.refuse();
      await vi.advanceTimersByTimeAsync(10);
      expect(fetched).toEqual(['session']);
      await vi.advanceTimersByTimeAsync(seconds * 1000 - 20);
      expect(FakeEventSource.opened).toHaveLength(count);
      await vi.advanceTimersByTimeAsync(10);
      expect(FakeEventSource.opened).toHaveLength(count + 1);
    }
    FakeEventSource.latest.open();
    FakeEventSource.latest.refuse();
    const count = FakeEventSource.opened.length;
    await vi.advanceTimersByTimeAsync(5_000);
    expect(FakeEventSource.opened).toHaveLength(count + 1);
  });

  it.each(['open', 'interrupt', 'refuse'] as const)('ends completely after %s', async (state) => {
    FakeEventSource.latest.open();
    FakeEventSource.latest.send('instance.updated', 'a');
    FakeEventSource.latest[state]();
    await vi.advanceTimersByTimeAsync(0);
    stop();
    expect(FakeEventSource.latest.readyState).toBe(FakeEventSource.CLOSED);
    expect(await fetchedWithin(120_000)).toEqual([]);
    expect(FakeEventSource.opened).toHaveLength(1);
  });
});
