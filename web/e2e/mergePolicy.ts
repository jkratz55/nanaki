import { expect, type Page } from '@playwright/test';
import type { EnvironmentList, Me, MergePolicy } from '../src/api/generated';

const environmentName = 'dev';

/**
 * Sets whether changes in the development environment need approval, and returns what applied
 * before. The page has to be an administrator's.
 */
export async function setMergePolicy(page: Page, mergePolicy: MergePolicy): Promise<MergePolicy> {
  const me = (await (await page.request.get('/api/v1/me')).json()) as Me;
  const list = await page.request.get('/api/v1/admin/environments');
  const { items } = (await list.json()) as EnvironmentList;
  const environment = items.find(({ name }) => name === environmentName);
  if (environment === undefined) {
    throw new Error(`There is no environment ${environmentName}. Has "make dev-up" been run?`);
  }
  const answer = await page.request.put(`/api/v1/admin/environments/${environment.id}`, {
    headers: { 'X-CSRF-Token': me.csrfToken ?? '', 'If-Match': environment.etag },
    data: { settings: { ...environment.settings, mergePolicy } },
  });
  expect(answer.ok(), await answer.text()).toBe(true);
  return environment.settings.mergePolicy;
}
