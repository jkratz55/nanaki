import { screen, waitFor, within } from '@testing-library/react';
import { delay, http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { CreateInstanceRequest, FieldError, ValidationResult } from '@/api/generated';
import { routes } from '@/app/router';
import { choose } from '@/test/choose';
import {
  derivedRedis,
  paymentsTeam,
  platformCostCenter,
  productionEnvironment,
  searchTeam,
  testEnvironment,
} from '@/test/fixtures/catalog';
import { creation } from '@/test/fixtures/changeRequest';
import { redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const request: CreateInstanceRequest = {
  engine: 'redis',
  name: 'orders-cache',
  environmentId: productionEnvironment.id,
  teamId: paymentsTeam.id,
  costCenterId: platformCostCenter.id,
  version: '8.12.0',
  memoryMb: 1024,
  replicas: 3,
  tls: false,
  config: {},
};

async function show(search = '') {
  const view = renderRoutes(routes, `/instances/new${search}`);
  await screen.findByRole('form', { name: 'New instance' });
  return view;
}

/** Makes the Portal answer with these problems, and records what it is asked. */
function validateWith(
  problemsOf: (body: CreateInstanceRequest) => FieldError[],
  rest: Partial<ValidationResult> = {},
) {
  const asked: CreateInstanceRequest[] = [];
  server.use(
    http.post<never, CreateInstanceRequest>('/api/v1/instances/validate', async (info) => {
      const body = await info.request.json();
      asked.push(body);
      const fields = problemsOf(body);
      return HttpResponse.json({
        valid: fields.length === 0,
        fields,
        derived: derivedRedis,
        warnings: [],
        ...rest,
      });
    }),
  );
  return asked;
}

/** Records the instances that are created. */
function acceptCreation() {
  const created: CreateInstanceRequest[] = [];
  server.use(
    http.post<never, CreateInstanceRequest>('/api/v1/instances', async (info) => {
      created.push(await info.request.json());
      const body = { instance: redisInstance, changeRequest: creation, warnings: [] };
      return HttpResponse.json(body, { status: 202 });
    }),
  );
  return created;
}

const field = (name: string) => screen.getByRole('textbox', { name });
const numberField = (name: string) => screen.getByRole('spinbutton', { name });
const select = (name: string) => screen.getByRole('combobox', { name });
const submitButton = () => screen.getByRole('button', { name: 'Provision instance' });
const summary = () => within(screen.getByRole('region', { name: 'Summary' }));

describe('ProvisionPage', () => {
  it('creates an instance and goes to its page', async () => {
    const created = acceptCreation();
    const { user, router } = await show();
    await user.type(field('Name'), 'orders-cache');
    await user.click(submitButton());
    expect(await screen.findByRole('heading', { level: 1, name: 'orders-cache' })).toBeVisible();
    expect(router.state.location.pathname).toBe(`/instances/${redisInstance.id}`);
    expect(created).toEqual([request]);
  });

  it('creates a Dragonfly instance with everything that can be chosen', async () => {
    const created = acceptCreation();
    const { user } = await show();
    await user.click(screen.getByRole('radio', { name: 'Dragonfly' }));
    await user.type(field('Name'), 'sessions');
    await user.clear(numberField('Memory per pod'));
    await user.type(numberField('Memory per pod'), '2048');
    await user.click(screen.getByRole('button', { name: '3' }));
    await user.clear(numberField('Shards'));
    await user.type(numberField('Shards'), '4');
    await choose(user, select('Schedule'), 'Every 6 hours');
    await user.type(numberField('Snapshot storage per pod'), '6');
    await user.click(screen.getByRole('switch', { name: 'Tiering' }));
    await user.click(screen.getByRole('switch', { name: 'TLS' }));
    await user.click(screen.getByRole('button', { name: 'Advanced configuration' }));
    await user.click(select('Add a setting'));
    await user.click(await screen.findByRole('option', { name: /cache_mode/ }));
    await user.click(screen.getByRole('switch', { name: 'cache_mode' }));
    await user.type(field('Reason (optional)'), 'Launch');
    await user.click(submitButton());
    await waitFor(() => {
      expect(created).toHaveLength(1);
    });
    expect(created[0]).toEqual({
      ...request,
      engine: 'dragonfly',
      name: 'sessions',
      version: '1.40.0',
      memoryMb: 2048,
      replicas: 3,
      tls: true,
      config: { cache_mode: 'false' },
      dragonfly: {
        shards: 4,
        snapshot: { cron: '0 */6 * * *', storageGb: 6 },
        tieringStorageGb: 8,
      },
      reason: 'Launch',
    });
  });

  it('begins with the engine that the address names', async () => {
    await show('?engine=dragonfly');
    expect(screen.getByRole('radio', { name: 'Dragonfly' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Dragonfly' })).toHaveAccessibleDescription(
      'Multi-threaded, Redis-compatible',
    );
    expect(screen.getByRole('region', { name: 'Durability' })).toBeVisible();
  });

  it('shows what the user will get and what happens next', async () => {
    const asked = validateWith(() => []);
    const { user } = await show();
    expect(await summary().findByText('3, and 2 for the proxy')).toBeVisible();
    expect(summary().getByText(/must be approved before it is applied/)).toBeVisible();
    expect(screen.getByText('Changes need approval by Platform Engineering')).toBeVisible();
    expect(screen.getByText('redis-orders-cache')).toBeVisible();
    // The endpoints depend on the name.
    expect(summary().queryByText(derivedRedis.endpoints.primary)).toBeNull();
    await user.type(field('Name'), 'orders');
    expect(summary().getByText(derivedRedis.endpoints.primary)).toBeVisible();
    await waitFor(() => {
      expect(asked.at(-1)?.name).toBe('orders');
    });
    // One request for the whole word at most, not one per letter.
    expect(asked.length).toBeLessThan(4);
  });

  it('shows warnings of the Portal', async () => {
    validateWith(() => [], { warnings: [{ code: 'x', message: 'The licence is nearly used up' }] });
    await show();
    expect(await summary().findByText('The licence is nearly used up')).toBeVisible();
    expect(submitButton()).toBeEnabled();
  });

  it('leads to what is missing', async () => {
    const created = acceptCreation();
    const { user } = await show();
    expect(field('Name')).toBeValid();
    await user.click(submitButton());
    expect(await screen.findByText('Enter a name')).toBeVisible();
    expect(field('Name')).toBeInvalid();
    expect(field('Name')).toHaveFocus();
    expect(created).toEqual([]);
  });

  it('waits with its complaints until the user has left a field', async () => {
    const { user } = await show();
    await user.type(field('Name'), 'Or');
    await waitFor(() => {
      expect(field('Name')).toHaveValue('Or');
    });
    expect(field('Name')).toBeValid();
    await user.tab();
    expect(field('Name')).toBeInvalid();
    expect(field('Name')).toHaveAccessibleDescription(/^3 to 40 lowercase letters/);
  });

  it('gives the Portal the last word', async () => {
    validateWith(({ name }) =>
      name === 'orders' ? [{ field: 'name', code: 'name_taken', message: 'is taken' }] : [],
    );
    const { user } = await show();
    await user.type(field('Name'), 'orders');
    await user.tab();
    expect(await screen.findByText('Is taken')).toBeVisible();
    expect(submitButton()).toBeDisabled();
    await user.type(field('Name'), '2x');
    await waitFor(() => {
      expect(submitButton()).toBeEnabled();
    });
    expect(field('Name')).toBeValid();
  });

  it('keeps complaining when another engine is chosen', async () => {
    const { user } = await show();
    await user.type(field('Name'), 'Or');
    await user.tab();
    expect(field('Name')).toBeInvalid();
    await user.click(screen.getByRole('radio', { name: 'Dragonfly' }));
    expect(select('Version')).toHaveTextContent('1.40.0');
    expect(field('Name')).toBeInvalid();
  });

  it('complains at once about what was chosen, not typed', async () => {
    validateWith(({ version }) =>
      version === '8.2.1' ? [{ field: 'version', code: 'x', message: 'is being retired' }] : [],
    );
    const { user } = await show();
    await choose(user, select('Version'), '8.2.1');
    expect(await screen.findByText('Is being retired')).toBeVisible();
  });

  it('keeps the summary until there is a new one, but not once something is missing', async () => {
    const { user } = await show();
    expect(await summary().findByText('768 MiB')).toBeVisible();
    let isAsked = false;
    server.use(
      http.post('/api/v1/instances/validate', async () => {
        isAsked = true;
        await delay('infinite');
      }),
    );
    await user.click(screen.getByRole('button', { name: '5' }));
    expect(screen.getByRole('region', { name: 'Summary' })).toHaveAttribute('aria-busy', 'true');
    await waitFor(() => {
      expect(isAsked).toBe(true);
    });
    expect(summary().getByText('768 MiB')).toBeVisible();
    await user.clear(numberField('Memory per pod'));
    expect(summary().getByText(/^Choose an environment.* and the size/)).toBeVisible();
  });

  it('shows a problem that belongs to no field above the button', async () => {
    validateWith(() => [{ field: 'quota', code: 'x', message: 'is used up' }]);
    await show();
    expect(await summary().findByText('quota is used up')).toBeVisible();
    expect(submitButton()).toBeDisabled();
  });

  it('shows why the Portal has refused the request', async () => {
    server.use(
      http.post('/api/v1/instances', () => problem(409, 'name_taken', 'The name is taken')),
    );
    const { user } = await show();
    await user.type(field('Name'), 'orders');
    await user.click(submitButton());
    expect(await summary().findByText('The name is taken')).toBeVisible();
    await user.type(field('Name'), '-new');
    expect(summary().queryByText('The name is taken')).toBeNull();
  });

  it('assigns the errors of a refused request to the fields', async () => {
    const fields = [{ field: 'memoryMb', code: 'x', message: 'must be less' }];
    server.use(
      http.post('/api/v1/instances', () =>
        problem(422, 'validation_failed', 'Something is wrong', { fields }),
      ),
    );
    const { user } = await show();
    await user.type(field('Name'), 'orders');
    await user.click(submitButton());
    expect(await screen.findByText('Must be less')).toBeVisible();
    expect(numberField('Memory per pod')).toBeInvalid();
  });

  it('sends the request only once', async () => {
    let count = 0;
    server.use(
      http.post('/api/v1/instances', async () => {
        count += 1;
        await delay('infinite');
      }),
    );
    const { user } = await show();
    await user.type(field('Name'), 'orders');
    await user.click(submitButton());
    await waitFor(() => {
      expect(submitButton()).toBeDisabled();
    });
    await user.type(field('Name'), '{Enter}');
    expect(count).toBe(1);
  });

  describe('with several environments and teams', () => {
    async function showAll() {
      server.use(
        http.get('/api/v1/catalog/environments', () =>
          HttpResponse.json({ items: [productionEnvironment, testEnvironment] }),
        ),
        http.get('/api/v1/teams', () =>
          HttpResponse.json({
            items: [
              paymentsTeam,
              searchTeam,
              { ...searchTeam, id: 'x', name: 'Old', active: false },
              { ...searchTeam, id: 'y', name: 'Tools', defaultCostCenter: null },
            ],
          }),
        ),
      );
      return show();
    }

    it('asks for what it cannot know', async () => {
      const asked = validateWith(() => []);
      const { user } = await showAll();
      expect(summary().getByText(/^Choose an environment, a team/)).toBeVisible();
      await user.type(field('Name'), 'orders');
      await user.click(submitButton());
      expect(await screen.findByText('Choose an environment')).toBeVisible();
      expect(screen.getByText('Choose a team')).toBeVisible();
      expect(screen.getByText('Choose a cost center')).toBeVisible();
      expect(asked).toEqual([]);
      await user.click(select('Team'));
      expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual([
        'Payments',
        'Search',
        'Tools',
      ]);
    });

    it('proposes the usual cost center of a team, unless the user has chosen another', async () => {
      const { user } = await showAll();
      await choose(user, select('Team'), 'Payments');
      expect(select('Cost center')).toHaveTextContent('CC-4411 · Payments Platform');
      await choose(user, select('Team'), 'Search');
      expect(select('Cost center')).toHaveTextContent('CC-5500 · Search');
      await choose(user, select('Cost center'), 'CC-4411 · Payments Platform');
      await choose(user, select('Team'), 'Tools');
      expect(select('Cost center')).toHaveTextContent('CC-4411 · Payments Platform');
    });

    it('adapts to the environment', async () => {
      const { user } = await showAll();
      await choose(user, select('Environment'), 'PROD · East US');
      await user.click(screen.getByRole('button', { name: '5' }));
      await user.click(screen.getByRole('switch', { name: 'TLS' }));
      await choose(user, select('Environment'), 'Test');
      expect(numberField('Memory per pod')).toHaveValue(512);
      expect(screen.getByRole('button', { name: '3' })).toHaveAttribute('aria-pressed', 'true');
      expect(screen.queryByRole('button', { name: '5' })).toBeNull();
      expect(screen.getByRole('switch', { name: 'TLS' })).toBeDisabled();
      expect(screen.getByRole('switch', { name: 'TLS' })).not.toBeChecked();
      expect(screen.getByText(/this environment has no certificate issuer/)).toBeVisible();
      expect(screen.getByText('Changes are applied automatically')).toBeVisible();
    });

    it('does not offer an environment without the engine', async () => {
      const { user } = await showAll();
      await user.click(screen.getByRole('radio', { name: 'Dragonfly' }));
      await user.click(select('Environment'));
      expect(screen.getByRole('option', { name: 'Test (no Dragonfly)' })).toHaveAttribute(
        'aria-disabled',
        'true',
      );
    });
  });

  it('points out that more shards need more memory', async () => {
    const { user } = await show('?engine=dragonfly');
    await user.clear(numberField('Shards'));
    await user.type(numberField('Shards'), '4');
    expect(await screen.findByText('Must be at least 2 GiB for 4 shards')).toBeVisible();
    expect(numberField('Memory per pod')).toBeInvalid();
  });

  it('sets a usual amount of memory with the slider', async () => {
    const { user } = await show();
    const slider = screen.getByRole('slider', { name: 'Usual amounts of memory' });
    expect(slider).toHaveAttribute('aria-valuetext', '1 GiB');
    slider.focus();
    await user.keyboard('{ArrowRight}');
    expect(numberField('Memory per pod')).toHaveValue(1536);
    await user.clear(numberField('Memory per pod'));
    await user.type(numberField('Memory per pod'), '1792');
    expect(slider).toHaveAttribute('aria-valuetext', '1.5 GiB');
    expect(screen.getByText('1.75 GiB, in steps of 256 MiB')).toBeVisible();
  });

  it('explains a schedule of the user', async () => {
    const { user } = await show('?engine=dragonfly');
    await choose(user, select('Schedule'), 'Custom');
    const cron = field('Cron expression');
    await user.type(cron, '30 */6 * * *');
    expect(cron).toHaveAccessibleDescription('Every 6 hours, at 30 minutes past');
    await user.clear(cron);
    await user.type(cron, 'daily');
    await user.tab();
    expect(cron).toHaveAccessibleDescription('Must be five fields, such as 0 */6 * * *');
  });

  it('hides what belongs to snapshots without them', async () => {
    const { user } = await show('?engine=dragonfly');
    // The size comes from the Portal.
    expect(await screen.findByText(/^Leave it empty for 2 GiB/)).toBeVisible();
    expect(numberField('Snapshot storage per pod')).toHaveAttribute('placeholder', '2');
    await user.click(screen.getByRole('switch', { name: 'Snapshots' }));
    expect(screen.queryByRole('combobox', { name: 'Schedule' })).toBeNull();
    expect(screen.getByText(/cannot be enabled later/)).toBeVisible();
  });

  it('adds each setting once, with an input that suits it', async () => {
    const created = acceptCreation();
    const { user } = await show();
    await user.type(field('Name'), 'orders-cache');
    await user.click(screen.getByRole('button', { name: 'Advanced configuration' }));
    for (const name of [/^timeout/, /^maxmemory-policy/]) {
      await user.click(select('Add a setting'));
      await user.click(await screen.findByRole('option', { name }));
    }
    await user.click(select('Add a setting'));
    expect(screen.getAllByRole('option')).toHaveLength(1);
    await user.keyboard('{Escape}');
    // Nothing is sent as long as a value is missing.
    await user.click(submitButton());
    expect(await screen.findByText('Choose a value')).toBeVisible();
    expect(created).toEqual([]);
    await user.type(numberField('Value of timeout'), '300');
    await choose(user, select('Value of maxmemory-policy'), 'allkeys-lru');
    expect(screen.getByRole('button', { name: 'Advanced configuration (2)' })).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Remove timeout' }));
    await user.click(submitButton());
    await waitFor(() => {
      expect(created).toHaveLength(1);
    });
    expect(created[0]?.config).toEqual({ 'maxmemory-policy': 'allkeys-lru' });
  });

  it('opens the settings again if something is wrong there', async () => {
    const { user } = await show();
    await user.type(field('Name'), 'orders');
    const settings = screen.getByRole('button', { name: /^Advanced configuration/ });
    await user.click(settings);
    await user.click(select('Add a setting'));
    await user.click(await screen.findByRole('option', { name: /^timeout/ }));
    await user.click(settings);
    expect(settings).toHaveAttribute('aria-expanded', 'false');
    await user.click(submitButton());
    await waitFor(() => {
      expect(settings).toHaveAttribute('aria-expanded', 'true');
    });
  });

  it('says why nothing can be created', async () => {
    server.use(http.get('/api/v1/teams', () => HttpResponse.json({ items: [] }), { once: true }));
    const { unmount } = renderRoutes(routes, '/instances/new');
    expect(await screen.findByText('You are in no team yet')).toBeVisible();
    unmount();
    server.use(http.get('/api/v1/catalog/environments', () => HttpResponse.json({ items: [] })));
    renderRoutes(routes, '/instances/new');
    expect(await screen.findByText('There is no environment yet')).toBeVisible();
  });

  it('offers to try again if something could not be loaded', async () => {
    server.use(
      http.get('/api/v1/catalog/versions', () => problem(403, 'forbidden', 'Not now'), {
        once: true,
      }),
    );
    const { user } = renderRoutes(routes, '/instances/new');
    expect(await screen.findByText('Not now')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('form', { name: 'New instance' })).toBeVisible();
  });
});
