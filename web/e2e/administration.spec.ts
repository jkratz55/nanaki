import { expect, test, type Page } from '@playwright/test';
import { signIn } from './users';

// Names of their own for each run: teams cannot be deleted.
const suffix = Date.now().toString(36);
const team = `E2E ${suffix}`;
const cluster = `e2e-${suffix}`;

let administrator: Page;

test.describe.configure({ mode: 'serial' });

test.beforeAll(async ({ browser }) => {
  administrator = await signIn(browser, 'administrator');
});

test('an administrator creates a team and decides who is in it', async () => {
  await administrator.getByRole('link', { name: 'Teams' }).click();
  await administrator.getByRole('button', { name: 'New team' }).click();
  const creation = administrator.getByRole('dialog', { name: 'New team' });
  await creation.getByRole('textbox', { name: 'Name' }).fill(team);
  await creation.getByRole('textbox', { name: 'Identifier' }).fill(`e2e-${suffix}`);
  await creation.getByRole('button', { name: 'Create team' }).click();
  await expect(creation).toBeHidden();
  await administrator.getByRole('link', { name: team }).click();
  await expect(administrator.getByRole('heading', { level: 1, name: team })).toBeVisible();

  // Somebody who has never signed in.
  const email = `${suffix}@example.com`;
  await administrator.getByRole('button', { name: 'Add member' }).click();
  const addition = administrator.getByRole('dialog', { name: `Add a member to ${team}` });
  await addition.getByRole('textbox', { name: 'E-mail address' }).fill(email);
  await addition.getByRole('button', { name: 'Add member' }).click();
  const member = administrator.getByRole('row', { name: new RegExp(email) });
  await expect(member).toContainText('Pending');
  await member.getByRole('button', { name: `Remove: ${email}` }).click();
  await administrator.getByRole('button', { name: 'Remove member' }).click();
  await expect(member).toHaveCount(0);

  await administrator.getByRole('button', { name: 'Edit' }).click();
  const change = administrator.getByRole('dialog', { name: `Edit ${team}` });
  await change.getByRole('switch', { name: 'Active' }).click();
  await change.getByRole('button', { name: 'Save' }).click();
  await expect(administrator.locator('header').getByText('Inactive')).toBeVisible();
});

test('the token of a new cluster is shown exactly once', async () => {
  await administrator.getByRole('link', { name: 'Clusters' }).click();
  await administrator.getByRole('button', { name: 'New cluster' }).click();
  const creation = administrator.getByRole('dialog', { name: 'New cluster' });
  await creation.getByRole('textbox', { name: 'Name' }).fill(cluster);
  await creation.getByRole('textbox', { name: 'Identifier' }).fill(cluster);
  await creation.getByRole('button', { name: 'Add cluster' }).click();
  await expect(administrator.getByRole('heading', { level: 1, name: cluster })).toBeVisible();

  await administrator.getByRole('button', { name: 'Create token' }).click();
  const request = administrator.getByRole('dialog', { name: `New token for ${cluster}` });
  await request.getByRole('textbox', { name: 'Description' }).fill('For the browser suite');
  await request.getByRole('button', { name: 'Create token' }).click();
  const shown = administrator.getByRole('dialog', { name: 'The new token' });
  const token = /--from-literal=token=(\S+)/.exec(
    await shown.getByRole('region', { name: 'command' }).innerText(),
  )?.[1];
  expect(token?.length).toBeGreaterThan(20);
  await expect(shown.getByRole('button', { name: 'Close' })).toBeDisabled();
  await shown.getByRole('checkbox', { name: 'I have stored this token' }).check();
  await shown.getByRole('button', { name: 'Close' }).click();
  await expect(shown).toBeHidden();

  for (const when of ['at once', 'after loading the page again']) {
    await expect(administrator.getByText('For the browser suite')).toBeVisible();
    expect(await administrator.content(), when).not.toContain(token);
    await administrator.reload();
  }
  const kept = await administrator.evaluate(() => JSON.stringify([localStorage, sessionStorage]));
  expect(kept).not.toContain(token);
});

test('an administrator revokes the token and deletes the cluster', async () => {
  await administrator.getByRole('button', { name: 'Revoke: For the browser suite' }).click();
  await administrator.getByRole('button', { name: 'Revoke token' }).click();
  await expect(administrator.getByText('Revoked', { exact: true })).toBeVisible();

  await administrator.getByRole('button', { name: 'Delete' }).click();
  const dialog = administrator.getByRole('dialog', { name: `Delete ${cluster}?` });
  await dialog.getByRole('textbox').fill(cluster);
  await dialog.getByRole('button', { name: 'Delete cluster' }).click();
  await expect(administrator.getByRole('heading', { level: 1, name: 'Clusters' })).toBeVisible();
  await expect(administrator.getByRole('link', { name: cluster })).toHaveCount(0);
});

test('an administrator changes an environment, as JSON and back', async () => {
  await administrator.getByRole('link', { name: 'Environments' }).click();
  await administrator.getByRole('link', { name: 'Development' }).click();
  const form = administrator.getByRole('form', { name: 'Environment' });
  const position = form.getByRole('spinbutton', { name: 'Position' });
  const before = Number(await position.inputValue());
  for (const next of [before + 1, before]) {
    await position.fill(String(next));
    await form.getByRole('button', { name: 'Save' }).click();
    // It begins again with what was saved.
    await expect(form.getByRole('button', { name: 'Save' })).toBeDisabled();
    await expect(position).toHaveValue(String(next));
  }
  await form.getByRole('switch', { name: 'Edit the settings as JSON' }).click();
  const json = form.getByRole('textbox', { name: 'Settings as JSON' });
  const settings = JSON.parse(await json.inputValue()) as { production: boolean };
  await json.fill('{');
  await expect(form.getByRole('button', { name: 'Save' })).toBeDisabled();
  await json.fill(JSON.stringify({ ...settings, production: !settings.production }));
  await form.getByRole('switch', { name: 'Edit the settings as JSON' }).click();
  const production = form.getByRole('switch', { name: 'Production' });
  await expect(production).toBeChecked({ checked: !settings.production });
});

test('the audit log knows about all of this', async () => {
  await administrator.getByRole('link', { name: 'Audit log' }).click();
  await administrator.getByRole('combobox', { name: 'Action' }).fill('cluster_token.revoke');
  await administrator.getByRole('combobox', { name: 'Action' }).press('Enter');
  const details = administrator.getByRole('button', { name: 'Details of cluster_token.revoke' });
  await details.first().click();
  await expect(administrator.getByText('Request', { exact: true })).toBeVisible();
});
