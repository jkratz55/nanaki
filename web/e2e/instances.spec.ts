import { expect, test, type Locator, type Page } from '@playwright/test';
import type { MergePolicy } from '../src/api/generated';
import { setMergePolicy } from './mergePolicy';
import { signIn } from './users';

const minute = 60_000;

// A name of its own for each run: a deleted instance keeps its name until it is gone.
const name = `e2e-${Date.now().toString(36)}-cache`;

let developer: Page;
let administrator: Page;
let policy: MergePolicy;

/** The status next to the title. */
const status = (page: Page): Locator =>
  page
    .getByRole('article')
    .locator('header')
    .getByText(/^(Ready|Updating|Provisioning|Applied)$/);

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser }) => {
  developer = await signIn(browser, 'developer');
  administrator = await signIn(browser, 'administrator');
  policy = await setMergePolicy(administrator, 'auto');
});

test.afterAll(async () => {
  await setMergePolicy(administrator, policy);
});

test('a developer provisions Redis and watches it become ready', async () => {
  await developer.getByRole('link', { name: 'Provision' }).first().click();
  const form = developer.getByRole('form', { name: 'New instance' });
  await form.getByRole('textbox', { name: 'Name' }).fill(name);
  await form.getByRole('spinbutton', { name: 'Memory per pod' }).fill('256');
  const summary = form.getByRole('region', { name: 'Summary' });
  await expect(summary).toContainText(`${name}-haproxy.redis.svc.cluster.local:6379`);
  await expect(summary).toContainText('merged automatically');
  await summary.getByRole('button', { name: 'Provision instance' }).click();

  await expect(developer.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(developer.getByRole('region', { name: 'Provisioning' })).toBeVisible();
  // Without reloading the page.
  await expect(status(developer)).toHaveText('Ready', { timeout: 5 * minute });
  await expect(developer.getByRole('region', { name: 'Provisioning' })).toBeHidden();
});

test('a developer reveals the password', async () => {
  const credentials = developer.getByRole('region', { name: 'Credentials' });
  await credentials.getByRole('button', { name: 'Show password' }).click();
  await expect(credentials.getByRole('textbox', { name: 'Password' })).toHaveValue(/^\w{20,}$/);
  await credentials.getByRole('button', { name: 'Hide password' }).click();
  await expect(credentials.getByRole('textbox', { name: 'Password' })).toHaveValue(/^•+$/);
});

test('a developer looks into the instance', async () => {
  await developer.getByRole('tab', { name: 'Diagnostics' }).click();
  await developer.getByRole('button', { name: 'Ping' }).click();
  await developer.getByRole('button', { name: 'Run' }).click();
  const result = developer.getByRole('region', { name: 'Result' });
  await expect(result.getByRole('row', { name: /master Answers/ })).toHaveCount(1);
  await expect(result.getByRole('row', { name: /replica Answers/ })).toHaveCount(2);
});

test('a developer sees how the instance has been doing', async () => {
  await developer.getByRole('tab', { name: 'Metrics' }).click();
  const memory = developer.getByRole('figure', { name: 'Memory' });
  // The Agent measures every 30 seconds, and the page asks as often.
  await expect(memory).toBeVisible({ timeout: 2 * minute });
  await expect(memory.getByText('Limit for data')).toBeVisible();
});

test('a developer empties the instance', async () => {
  await developer.getByRole('button', { name: 'Flush' }).click();
  const dialog = developer.getByRole('dialog', { name: `Flush ${name}?` });
  await dialog.getByRole('textbox', { name: `Type ${name} to confirm` }).fill(name);
  await dialog.getByRole('button', { name: 'Flush all databases' }).click();
  const progress = developer.getByRole('dialog', { name: `Flush of ${name}` });
  await expect(progress.getByText(/^All databases are empty\./)).toBeVisible();
  await progress.getByRole('button', { name: 'Close' }).click();
});

test('a restart goes on without its window, and everybody can see it', async () => {
  await developer.getByRole('button', { name: 'Restart' }).click();
  const dialog = developer.getByRole('dialog', { name: `Restart ${name}?` });
  await dialog.getByRole('button', { name: 'Restart' }).click();
  const progress = developer.getByRole('dialog', { name: `Restart of ${name}` });
  await expect(progress.getByText('Running')).toBeVisible();
  await progress.getByRole('button', { name: 'Close' }).click();
  await expect(progress).toBeHidden();
  await expect(developer.getByRole('button', { name: 'Flush' })).toBeDisabled();

  await administrator.goto(developer.url());
  await administrator.getByRole('button', { name: 'Restart in progress' }).click();
  const watched = administrator.getByRole('dialog', { name: `Restart of ${name}` });
  await expect(watched.getByText(/^3 pods replaced in/)).toBeVisible({ timeout: 8 * minute });
  await watched.getByRole('button', { name: 'Close' }).click();
  await expect(developer.getByRole('button', { name: 'Restart', exact: true })).toBeEnabled();
  await expect(status(developer)).toHaveText('Ready', { timeout: minute });
});

test('a change waits for the approval of an administrator and is then applied', async () => {
  await setMergePolicy(administrator, 'approval');
  await developer.reload();
  await developer.getByRole('button', { name: 'Edit' }).click();
  const dialog = developer.getByRole('dialog', { name: `Edit ${name}` });
  await dialog.getByRole('spinbutton', { name: 'Memory per pod' }).fill('512');
  await dialog.getByRole('textbox', { name: 'Reason (optional)' }).fill('Sale next week');
  await expect(dialog.getByText('Pods will be replaced one at a time.')).toBeVisible();
  await expect(dialog.getByText('must be approved before it is applied')).toBeVisible();
  await dialog.getByRole('button', { name: 'Submit change' }).click();
  await expect(dialog).toBeHidden();
  await expect(
    developer.getByText('A change to this instance is waiting for approval.'),
  ).toBeVisible();
  await developer.getByRole('link', { name: 'Show the change' }).click();
  await expect(developer.getByRole('heading', { name: `Change of ${name}` })).toBeVisible();

  // The list of an administrator begins with what is waiting for them.
  await administrator.getByRole('link', { name: 'Changes' }).click();
  await administrator.getByRole('link', { name }).click();
  const memory = administrator.getByRole('row', { name: 'Memory per pod' });
  await expect(memory).toContainText('256 MiB');
  await expect(memory).toContainText('512 MiB');
  await expect(administrator.getByText('Sale next week')).toBeVisible();
  await administrator.getByRole('button', { name: 'Approve' }).click();
  const approval = administrator.getByRole('dialog', { name: 'Approve this change?' });
  await approval.getByRole('button', { name: 'Approve' }).click();

  await expect(status(administrator)).toHaveText('Applied', { timeout: 5 * minute });
  await expect(status(developer)).toHaveText('Applied');
});

test('a developer deletes the instance after typing its name', async () => {
  await setMergePolicy(administrator, 'auto');
  await developer.getByRole('link', { name: 'Show the instance' }).click();
  await developer.getByRole('button', { name: 'More actions' }).click();
  await developer.getByRole('menuitem', { name: 'Delete' }).click();
  const dialog = developer.getByRole('dialog', { name: `Delete ${name}?` });
  const confirm = dialog.getByRole('button', { name: 'Delete instance' });
  await expect(confirm).toBeDisabled();
  await dialog.getByRole('textbox', { name: `Type ${name} to confirm` }).fill(name);
  await confirm.click();
  await expect(
    developer.getByRole('article').locator('header').getByText('Deleted', { exact: true }),
  ).toBeVisible({ timeout: 3 * minute });
});
