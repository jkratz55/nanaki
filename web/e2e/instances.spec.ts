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
