import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ConfigKey } from '@/api/generated';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { adminConfigKeys } from '@/test/fixtures/admin';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

beforeEach(asAdministrator);

const flag: ConfigKey = {
  id: '01a2a330-0000-7000-8000-000000000409',
  engine: 'dragonfly',
  key: 'cache_mode',
  valueType: 'bool',
  enumValues: [],
  min: null,
  max: null,
  pattern: null,
  description: '',
  status: 'disabled',
  createdAt: '2026-07-01T08:00:00Z',
  updatedAt: '2026-07-01T08:00:00Z',
};

async function open(button: string, title: string) {
  const { user } = renderRoutes(routes, '/admin/config-keys');
  await user.click(await screen.findByRole('button', { name: button }));
  return { user, dialog: within(await screen.findByRole('dialog', { name: title })) };
}

describe('ConfigKeysPage', () => {
  it('allows a setting with one of several values', async () => {
    const sent = record('post', '/admin/config-keys', adminConfigKeys[1]);
    const { user, dialog } = await open('Allow a setting', 'Allow a setting');
    await user.type(dialog.getByRole('textbox', { name: 'Setting' }), 'appendfsync');
    await user.type(dialog.getByRole('textbox', { name: 'Pattern (optional)' }), '^x$');
    await choose(user, dialog.getByRole('combobox', { name: 'Type' }), 'One of several values');
    await user.click(dialog.getByRole('button', { name: 'Allow setting' }));
    const values = dialog.getByRole('textbox', { name: 'Values' });
    expect(values).toHaveAccessibleDescription('Enter at least one value');
    await user.type(values, 'always{Enter}{Enter} everysec, usually{Enter}');
    await user.click(dialog.getByRole('button', { name: 'Allow setting' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([
        {
          engine: 'redis',
          key: 'appendfsync',
          valueType: 'enum',
          enumValues: ['always', 'everysec, usually'],
          min: null,
          max: null,
          // What was typed for another type does not count.
          pattern: null,
          description: '',
          status: 'active',
        },
      ]);
    });
  });

  it('does not offer on and off for Redis, which has yes and no', async () => {
    const { user, dialog } = await open('Allow a setting', 'Allow a setting');
    await choose(user, dialog.getByRole('combobox', { name: 'Engine' }), 'Dragonfly');
    await choose(user, dialog.getByRole('combobox', { name: 'Type' }), 'On or off');
    await choose(user, dialog.getByRole('combobox', { name: 'Engine' }), 'Redis');
    await user.type(dialog.getByRole('textbox', { name: 'Setting' }), 'activedefrag');
    await user.click(dialog.getByRole('button', { name: 'Allow setting' }));
    expect(dialog.getByRole('combobox', { name: 'Type' })).toHaveAccessibleDescription(
      'Redis has yes and no instead: choose one of several values',
    );
    await user.click(dialog.getByRole('combobox', { name: 'Type' }));
    expect(await screen.findByRole('option', { name: 'On or off' })).toHaveAttribute(
      'aria-disabled',
      'true',
    );
  });

  it('asks whether Dragonfly knows a flag before allowing it', async () => {
    server.use(
      http.get('/api/v1/admin/config-keys', () =>
        HttpResponse.json({ items: [flag], page: 1, pageSize: 25, total: 1 }),
      ),
    );
    const sent = record('patch', '/admin/config-keys/:id', flag);
    const { user, dialog } = await open('Edit cache_mode', 'Edit cache_mode');
    expect(dialog.queryByRole('checkbox')).toBeNull();
    await user.click(dialog.getByRole('switch', { name: 'Allowed' }));
    expect(dialog.getByText(/does not start with a flag that it does not know/)).toBeVisible();
    expect(dialog.queryByText('Confirm this first')).toBeNull();
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    expect(dialog.getByText('Confirm this first')).toBeVisible();
    expect(sent).toEqual([]);
    await user.click(dialog.getByRole('checkbox', { name: 'Every active version has this flag' }));
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ status: 'active' }]);
    });
  });

  it('does not ask again about a flag that is allowed already', async () => {
    server.use(
      http.get('/api/v1/admin/config-keys', () =>
        HttpResponse.json({
          items: [{ ...flag, status: 'active' }],
          page: 1,
          pageSize: 25,
          total: 1,
        }),
      ),
    );
    const sent = record('patch', '/admin/config-keys/:id', flag);
    const { user, dialog } = await open('Edit cache_mode', 'Edit cache_mode');
    const description = dialog.getByRole('textbox', { name: 'Description (optional)' });
    await user.type(description, 'Evict');
    expect(dialog.queryByRole('checkbox')).toBeNull();
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ description: 'Evict' }]);
    });
  });

  it('compares the limits of numbers', async () => {
    const sent = record('patch', '/admin/config-keys/:id', adminConfigKeys[0]);
    const key = adminConfigKeys.find(({ valueType }) => valueType === 'int')?.key ?? '';
    const { user, dialog } = await open(`Edit ${key}`, `Edit ${key}`);
    const [min, max] = [
      dialog.getByRole('spinbutton', { name: 'Minimum (optional)' }),
      dialog.getByRole('spinbutton', { name: 'Maximum (optional)' }),
    ];
    await user.clear(min);
    await user.type(min, '5');
    await user.clear(max);
    await user.type(max, '4');
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    expect(max).toHaveAccessibleDescription('Must not be less than the minimum');
    await user.clear(max);
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ min: 5, max: null }]);
    });
  });
});
