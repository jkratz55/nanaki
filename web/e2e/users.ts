import { expect, type Browser, type Page } from '@playwright/test';

/** The users of the development realm (deploy/dev/README.md). Their passwords are public. */
export const users = {
  developer: { email: 'dev@example.com', password: 'dev' },
  administrator: { email: 'admin@example.com', password: 'admin' },
};

/** Opens a browser window of its own, in which the user is signed in. */
export async function signIn(browser: Browser, user: keyof typeof users): Promise<Page> {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto('/');
  await page.getByRole('textbox', { name: 'Username or email' }).fill(users[user].email);
  await page.getByRole('textbox', { name: 'Password' }).fill(users[user].password);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page.getByRole('heading', { level: 1, name: 'Instances' })).toBeVisible();
  return page;
}
