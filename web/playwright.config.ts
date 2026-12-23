import { defineConfig } from '@playwright/test';

const minute = 60_000;

/** The stack of "make e2e-up", or undefined to test against the development stack. */
const stack = process.env['E2E_DIR'];

/** Where the Portal expects the browser (test/e2e/environment/portal.yaml, deploy/dev/portal.yaml). */
const application = stack === undefined ? 'http://localhost:5173' : 'http://localhost:28088';

/** The Portal with the web application built in, and what stands in for Argo CD. */
const ownServers = [
  {
    command: `${stack}/bin/portal-with-web serve --config test/e2e/environment/portal.yaml`,
    cwd: '..',
    url: 'http://127.0.0.1:28081/readyz',
  },
  {
    command: `${stack}/bin/devsync --repository ${stack}/fleet.git --kubeconfig ${stack}/kubeconfig`,
    cwd: '..',
    wait: { stderr: /watching the fleet repository/ },
  },
];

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
  webServer:
    stack === undefined
      ? {
          command: 'npm run dev',
          url: process.env['NANAKI_URL'] ?? application,
          reuseExistingServer: true,
        }
      : ownServers,
});
