import '@testing-library/jest-dom/vitest';
import { cleanup, configure } from '@testing-library/react';
import { afterAll, afterEach, beforeAll, beforeEach, vi } from 'vitest';
import { configureClient, setCsrfToken } from '@/api/client';
import { client } from '@/api/generated/client.gen';
import { goToLogin } from '@/app/session/login';
import { FakeEventSource } from './FakeEventSource';
import { server } from './server';

// jsdom cannot leave a page. Tests check where the application wanted to go.
vi.mock('@/app/session/leavePage', () => ({ leavePage: vi.fn() }));
vi.mock('@/app/session/reloadPage', () => ({ reloadPage: vi.fn() }));

// One second, the default, is not enough for the first page on a busy machine.
configure({ asyncUtilTimeout: 5000 });

beforeAll(() => {
  server.listen({ onUnhandledFrame: 'error' });
});

beforeEach(() => {
  configureClient(goToLogin);
  // Node's Request accepts no relative addresses, unlike a browser's.
  client.setConfig({ baseUrl: `${window.location.origin}/api/v1` });
  vi.stubGlobal('innerWidth', 1440);
  vi.stubGlobal('EventSource', FakeEventSource);
  vi.stubGlobal('matchMedia', (query: string) => ({
    // jsdom has no layout. This is enough for the breakpoints of the theme.
    matches: window.innerWidth >= Number(/min-width: *(\d+)px/.exec(query)?.[1] ?? Infinity),
    media: query,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    addListener: vi.fn(),
    removeListener: vi.fn(),
  }));
});

afterEach(() => {
  cleanup();
  server.resetHandlers();
  setCsrfToken(null);
  FakeEventSource.opened.length = 0;
  localStorage.clear();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

afterAll(() => {
  server.close();
});
