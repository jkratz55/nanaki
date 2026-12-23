import { hashKey, type QueryClient, type QueryKey } from '@tanstack/react-query';
import type { StreamEvent } from '@/api/generated';
import { setEventStreamOpen } from '@/api/eventStream';
import { queryKeys } from '@/api/queryKeys';
import { invalidate, keysOf, liveKeys, updateEvents } from './invalidation';

const eventsUrl = '/api/v1/events';
/** Events of this time are handled together, because one change often causes several. */
const collectMs = 500;
/** How often to look for changes without the stream. */
const pollMs = 15_000;
const firstRetryMs = 5_000;
const longestRetryMs = 60_000;
const everything: QueryKey = [];

/**
 * Listens to the Portal's event stream and marks what has changed as outdated (SPEC §15.8).
 * While there is no stream, it looks for changes every 15 seconds.
 *
 * @returns A function that ends it.
 */
export function followEvents(queryClient: QueryClient): () => void {
  let source: EventSource;
  let hasBeenOpen = false;
  let retryMs = firstRetryMs;
  let retry: number | undefined;
  let poll: number | undefined;
  let flush: number | undefined;
  const outdated = new Map<string, QueryKey>();

  const report = (keys: readonly QueryKey[]) => {
    for (const key of keys) {
      outdated.set(hashKey(key), key);
    }
    flush ??= window.setTimeout(() => {
      flush = undefined;
      const all = [...outdated.values()];
      outdated.clear();
      invalidate(queryClient, all);
    }, collectMs);
  };

  const startPolling = () => {
    poll ??= window.setInterval(() => {
      invalidate(queryClient, liveKeys);
    }, pollMs);
  };

  const connect = () => {
    source = new EventSource(eventsUrl);
    source.addEventListener('open', () => {
      setEventStreamOpen(true);
      window.clearInterval(poll);
      poll = undefined;
      retryMs = firstRetryMs;
      if (hasBeenOpen) {
        report([everything]); // Nobody has told us what we have missed.
      }
      hasBeenOpen = true;
    });
    source.addEventListener('error', () => {
      setEventStreamOpen(false);
      startPolling();
      if (source.readyState !== EventSource.CLOSED) {
        return; // The browser tries again by itself.
      }
      // The Portal answered with an error, which the browser does not show us. If the session
      // has ended, this request starts the login.
      invalidate(queryClient, [queryKeys.session]);
      retry = window.setTimeout(connect, retryMs);
      retryMs = Math.min(2 * retryMs, longestRetryMs);
    });
    source.addEventListener('resync', () => {
      report([everything]);
    });
    for (const type of updateEvents) {
      source.addEventListener(type, (event: MessageEvent<string>) => {
        const { id } = JSON.parse(event.data) as StreamEvent;
        report(keysOf(type, id));
      });
    }
  };

  startPolling();
  connect();
  return () => {
    source.close();
    setEventStreamOpen(false);
    window.clearTimeout(retry);
    window.clearTimeout(flush);
    window.clearInterval(poll);
  };
}
