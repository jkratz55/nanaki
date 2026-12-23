import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

const portal = 'http://localhost:8080';

export default defineConfig({
  plugins: [react()],
  resolve: { tsconfigPaths: true },
  server: {
    port: 5173,
    // The Portal's configuration for development names this port (deploy/dev/portal.yaml).
    strictPort: true,
    // The browser sees one origin, so the session cookie works as it does in production.
    proxy: { '/api': portal, '/auth': portal, '/webhooks': portal },
  },
  optimizeDeps: {
    // Those of the pages as well, which are loaded separately. Otherwise the server finds them
    // when somebody opens a page for the first time, and reloads the application.
    entries: ['index.html', 'src/**/*.{ts,tsx}', '!src/**/*.test.{ts,tsx}', '!src/test/**'],
  },
  build: {
    // The Content-Security-Policy does not allow fonts in data: URLs (SPEC §13.15).
    assetsInlineLimit: 0,
    // React and MUI take most of it. Pages are loaded separately.
    chunkSizeWarningLimit: 800,
  },
  test: {
    environment: 'jsdom',
    // More than what the helpers of testing-library wait for, so that they say what is missing.
    testTimeout: 20_000,
    // The others are for Playwright.
    include: ['src/**/*.test.{ts,tsx}'],
    setupFiles: ['src/test/setup.ts'],
    restoreMocks: true,
  },
});
