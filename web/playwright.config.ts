import { defineConfig } from '@playwright/test';

/** Where the Portal of the development stack expects the browser (deploy/dev/portal.yaml). */
const application = 'http://localhost:5173';

const minute = 60_000;

export default defineConfig({
  testDir: 'e2e',
  outputDir: 'test-results',
  // The tests share one cluster and change the settings of its environment.
  workers: 1,
  // A cluster takes its time to start and to replace pods.
  timeout: 10 * minute,
  expect: { timeout: 15_000 },
  forbidOnly: process.env['CI'] !== undefined,
  reporter: 'list',
  use: {
    baseURL: process.env['NANAKI_URL'] ?? application,
    // The installed Chrome. Playwright's own browsers would have to be downloaded.
    channel: 'chrome',
    viewport: { width: 1440, height: 900 },
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
  webServer: {
    command: 'npm run dev',
    url: process.env['NANAKI_URL'] ?? application,
    reuseExistingServer: true,
  },
});
