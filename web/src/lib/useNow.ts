import { useSyncExternalStore } from 'react';

const tickMs = 30_000;
let now = Date.now();
let timer: number | undefined;
const listeners = new Set<() => void>();

// One timer for all, because a table can show a hundred times.
function subscribe(listener: () => void): () => void {
  if (listeners.size === 0) {
    now = Date.now();
    timer = window.setInterval(() => {
      now = Date.now();
      for (const notify of listeners) {
        notify();
      }
    }, tickMs);
  }
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0) {
      window.clearInterval(timer);
    }
  };
}

/** Returns the current time in milliseconds. It moves on every 30 seconds. */
export function useNow(): number {
  return useSyncExternalStore(subscribe, () => now);
}
