import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { Environment, EnvironmentSettings } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { environment, newCluster } from '@/test/fixtures/admin';
import { problem } from '@/test/problem';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const address = `/admin/environments/${environment.id}`;
const path = '/admin/environments/:id';

beforeEach(asAdministrator);

/** Says how many managed instances the environment has. */
function haveInstances(total: { redis: number; dragonfly: number }) {
  server.use(
    http.get('/api/v1/instances', ({ request }) => {
      const query = new URL(request.url).searchParams;
      const engine = query.get('engine') === 'redis' ? 'redis' : 'dragonfly';
      const count = query.get('managed') === 'true' ? total[engine] : 9;
      return HttpResponse.json({ items: [], page: 1, pageSize: 1, total: count });
    }),
  );
}

async function edit() {
  const view = renderRoutes(routes, address);
  await screen.findByRole('form', { name: 'Environment' });
  return { ...view, save: screen.getByRole('button', { name: 'Save' }) };
}

const section = (name: string) => within(screen.getByRole('region', { name }));
const json = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Settings as JSON' });
const type = (value: string) => fireEvent.change(json(), { target: { value } });

describe('EnvironmentForm', () => {
  it('sends the whole document with one change', async () => {
    const sent = record('put', path, environment);
    const { user, save } = await edit();
    expect(save).toBeDisabled();
    const most = section('Redis').getByRole('spinbutton', { name: 'Most memory per pod' });
    await user.clear(most);
    await user.type(most, '4096');
    await user.click(save);
    expect(await screen.findByText('Saved the environment East US')).toBeVisible();
    const { settings } = environment;
    expect(sent.map(({ body }) => body)).toEqual([
      {
        displayName: 'East US',
        active: true,
        sortOrder: 10,
        settings: { ...settings, redis: { ...settings.redis, maxMemoryMb: 4096 } },
      },
    ]);
  });

  it('creates an environment for the cluster in the address', async () => {
    const sent = record('post', '/admin/environments', { ...environment, displayName: 'Test' });
    const { user, router } = renderRoutes(
      routes,
      `/admin/environments/new?cluster=${newCluster.id}`,
    );
    await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'Test');
    await user.click(screen.getByRole('button', { name: 'Create environment' }));
    expect(screen.getByRole('textbox', { name: 'Identifier' })).toBeInvalid();
    await user.type(screen.getByRole('textbox', { name: 'Identifier' }), 'test');
    const cluster = screen.getByRole('combobox', { name: 'Cluster' });
    expect(cluster).toHaveTextContent('AKS test (aks-test)');
    await user.click(cluster);
    // The other cluster has an environment already.
    expect(await screen.findAllByRole('option')).toHaveLength(1);
    await user.keyboard('{Escape}');
    await user.click(screen.getByRole('button', { name: 'Create environment' }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe(address);
    });
    expect(sent.map(({ body }) => body)).toEqual([
      expect.objectContaining({
        name: 'test',
        displayName: 'Test',
        clusterId: newCluster.id,
        settings: expect.not.objectContaining({ tls: expect.anything() as unknown }) as unknown,
      }),
    ]);
  });

  it('shows what the Portal refuses at the field', async () => {
    const field = 'settings.redis.storageClassName';
    const fields = [
      { field, code: 'invalid', message: 'does not exist' },
      { field: 'settings', code: 'too_long', message: 'is too long' },
    ];
    record('put', path, problem(422, 'validation_failed', 'The request is invalid.', { fields }));
    const { user, save } = await edit();
    await user.click(screen.getByRole('switch', { name: 'Active' }));
    await user.click(save);
    await waitFor(() => {
      expect(section('Redis').getByRole('textbox', { name: 'Storage class' })).toBeInvalid();
    });
    expect(screen.getByText('settings is too long')).toBeVisible();
    await user.click(screen.getByRole('switch', { name: 'Edit the settings as JSON' }));
    expect(screen.getByText('redis.storageClassName: Does not exist')).toBeVisible();
  });

  it('protects the namespace of an engine that has managed instances', async () => {
    haveInstances({ redis: 2, dragonfly: 0 });
    await edit();
    await waitFor(() => {
      expect(section('Dragonfly').getByRole('textbox', { name: 'Namespace' })).toBeEnabled();
    });
    expect(section('Redis').getByRole('textbox', { name: 'Namespace' })).toBeDisabled();
  });

  it('warns while every pod of the monitoring can run commands', async () => {
    const { user } = await edit();
    const network = section('Network policy');
    const warning = /anybody can run any command/;
    const namespaces = network.getByRole('textbox', { name: 'Monitoring namespaces' });
    await user.clear(namespaces);
    expect(network.queryByText(warning)).toBeNull();
    await user.type(namespaces, 'monitoring');
    expect(network.getByText(warning)).toBeVisible();
    await user.type(network.getByRole('textbox', { name: 'Monitoring pod labels' }), 'app=prom');
    expect(network.queryByText(warning)).toBeNull();
    await user.click(network.getByRole('switch', { name: 'Network policies' }));
    expect(network.getByText(/Every pod in the cluster can connect/)).toBeVisible();
  });

  it('adds and removes tolerations', async () => {
    const sent = record('put', path, environment);
    const { user, save } = await edit();
    const add = screen.getByRole('button', { name: 'Add a toleration' });
    await user.click(add);
    await user.click(add);
    await user.click(screen.getByRole('button', { name: 'Remove toleration 1' }));
    const row = within(screen.getByRole('group', { name: 'Toleration 1' }));
    await user.type(row.getByRole('textbox', { name: 'Key' }), 'cache');
    await choose(user, row.getByRole('combobox', { name: 'Operator' }), 'Exists');
    expect(row.queryByRole('textbox', { name: 'Value' })).toBeNull();
    await user.click(save);
    await waitFor(() => {
      expect(sent).toHaveLength(1);
    });
    const { settings } = sent[0]?.body as { settings: EnvironmentSettings };
    expect(settings.scheduling.tolerations).toEqual([{ key: 'cache', operator: 'Exists' }]);
  });
});

describe('settings as JSON', () => {
  it('are the same as in the fields, in both directions', async () => {
    const sent = record('put', path, environment);
    const { user, save } = await edit();
    await user.click(section('Dragonfly').getByRole('switch', { name: 'Offer Dragonfly' }));
    const toggle = screen.getByRole('switch', { name: 'Edit the settings as JSON' });
    await user.click(toggle);
    const document = JSON.parse(json().value) as EnvironmentSettings;
    expect(document).toEqual({
      ...environment.settings,
      dragonfly: { ...environment.settings.dragonfly, enabled: false },
    });
    type(JSON.stringify({ ...document, mergePolicy: 'auto' }));
    await user.click(toggle);
    expect(section('General').getByRole('combobox', { name: 'Changes' })).toHaveTextContent(
      'Are merged at once',
    );
    await user.click(save);
    await waitFor(() => {
      expect(sent.map(({ body }) => (body as Environment).settings)).toEqual([
        { ...document, mergePolicy: 'auto' },
      ]);
    });
  });

  it('cannot be saved or left while they cannot be read', async () => {
    const sent = record('put', path, environment);
    const { user, save } = await edit();
    await user.click(screen.getByRole('switch', { name: 'Active' }));
    const toggle = screen.getByRole('switch', { name: 'Edit the settings as JSON' });
    await user.click(toggle);
    const before = json().value;
    type('{"production": tru');
    expect(json()).toBeInvalid();
    expect(save).toBeDisabled();
    expect(toggle).toBeDisabled();
    fireEvent.submit(screen.getByRole('form', { name: 'Environment' }));
    type(before);
    expect(json()).toBeValid();
    expect(toggle).toBeEnabled();
    expect(sent).toEqual([]);
    await user.click(save);
    await waitFor(() => {
      expect(sent).toHaveLength(1);
    });
  });

  it('say which setting is wrong', async () => {
    const sent = record('put', path, environment);
    const { user, save } = await edit();
    await user.click(screen.getByRole('switch', { name: 'Edit the settings as JSON' }));
    type(json().value.replace(/"issuerName": ".*"/, '"issuerName": ""'));
    await user.click(save);
    expect(await screen.findByText(/^tls\.issuerName: /)).toBeVisible();
    expect(sent).toEqual([]);
  });
});

describe('EnvironmentEditor', () => {
  it('tells when somebody else has changed the environment', async () => {
    const { user, queryClient } = await edit();
    await user.click(screen.getByRole('switch', { name: 'Active' }));
    const next = { ...environment, displayName: 'West US', updatedAt: '2026-07-03T08:00:00Z' };
    server.use(http.get(`/api/v1${address}`, () => HttpResponse.json(next)));
    await queryClient.invalidateQueries({ queryKey: queryKeys.admin.environments.all });
    const reload = await screen.findByRole('button', { name: 'Reload' });
    // Nothing is lost until the user says so.
    expect(screen.getByRole('switch', { name: 'Active' })).not.toBeChecked();
    await user.click(reload);
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('West US');
    expect(screen.getByRole('switch', { name: 'Active' })).toBeChecked();
    expect(screen.queryByRole('button', { name: 'Reload' })).toBeNull();
  });

  it('does not overwrite what somebody else has just saved', async () => {
    const next = { ...environment, displayName: 'West US', updatedAt: '2026-07-03T08:00:00Z' };
    const based: (string | null)[] = [];
    server.use(
      http.put(`/api/v1${path}`, ({ request }) => {
        based.push(request.headers.get('If-Match'));
        return problem(412, 'precondition_failed', 'The environment has changed.');
      }),
    );
    const { user, save } = await edit();
    await user.click(screen.getByRole('switch', { name: 'Active' }));
    server.use(http.get(`/api/v1${address}`, () => HttpResponse.json(next)));
    await user.click(save);
    expect(await screen.findByText('The environment has changed.')).toBeVisible();
    expect(based).toEqual([environment.etag]);
    await user.click(await screen.findByRole('button', { name: 'Reload' }));
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('West US');
  });

  it('takes no input that would be lost while it saves', async () => {
    let answer: () => void = () => undefined;
    const isAnswered = new Promise<void>((resolve) => {
      answer = resolve;
    });
    server.use(
      http.put(`/api/v1${path}`, async () => {
        await isAnswered;
        return problem(422, 'validation_failed', 'Not like this');
      }),
    );
    const { user, save } = await edit();
    const name = screen.getByRole('textbox', { name: 'Name' });
    await user.click(screen.getByRole('switch', { name: 'Active' }));
    expect(name).toBeEnabled();
    await user.click(save);
    await waitFor(() => {
      expect(name).toBeDisabled();
    });
    answer();
    expect(await screen.findByText('Not like this')).toBeVisible();
    expect(name).toBeEnabled();
  });

  it('begins again with what was saved', async () => {
    const saved = { ...environment, active: false, updatedAt: '2026-07-04T08:00:00Z' };
    record('put', path, saved);
    const { user, save } = await edit();
    await user.click(screen.getByRole('switch', { name: 'Active' }));
    server.use(http.get(`/api/v1${address}`, () => HttpResponse.json(saved)));
    await user.click(save);
    await screen.findByText('Saved the environment East US');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
    });
    expect(screen.getByRole('switch', { name: 'Active' })).not.toBeChecked();
    expect(screen.queryByRole('button', { name: 'Reload' })).toBeNull();
  });
});
