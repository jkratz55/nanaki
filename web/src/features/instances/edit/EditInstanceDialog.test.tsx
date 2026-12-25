import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { InstanceDetail, UpdateInstanceRequest, ValidationResult } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { routes } from '@/app/router';
import { choose } from '@/test/choose';
import {
  derivedRedis,
  paymentsTeam,
  productionEnvironment,
  searchTeam,
} from '@/test/fixtures/catalog';
import { creation } from '@/test/fixtures/changeRequest';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const updateRequest = { ...creation, type: 'update' } as const;

/** Opens the dialog for an instance. */
async function edit(instance: InstanceDetail = redisInstance) {
  server.use(http.get(`/api/v1/instances/${instance.id}`, () => HttpResponse.json(instance)));
  const view = renderRoutes(routes, `/instances/${instance.id}`);
  await view.user.click(await screen.findByRole('button', { name: 'Edit' }));
  const dialog = await screen.findByRole('dialog', { name: `Edit ${instance.name}` });
  await within(dialog).findByRole('form');
  return { ...view, dialog: within(dialog) };
}

/** Makes the Portal name these consequences, and records what it is asked. */
function answerWith(
  changes: NonNullable<ValidationResult['derived']>['changes'],
  rest: Partial<ValidationResult> = {},
) {
  const asked: UpdateInstanceRequest[] = [];
  server.use(
    http.post<never, UpdateInstanceRequest>('/api/v1/instances/:id/validate', async (info) => {
      asked.push(await info.request.json());
      const derived = { ...derivedRedis, changes };
      return HttpResponse.json({ valid: true, fields: [], derived, warnings: [], ...rest });
    }),
  );
  return asked;
}

/** Accepts changes, and records them with the version that they are based on. */
function acceptChanges(changeRequest: typeof updateRequest | null = updateRequest) {
  const sent: { body: UpdateInstanceRequest; etag: string | null }[] = [];
  server.use(
    http.put<never, UpdateInstanceRequest>('/api/v1/instances/:id', async ({ request }) => {
      sent.push({ body: await request.json(), etag: request.headers.get('If-Match') });
      const instance = { ...redisInstance, name: 'orders-cache', memoryMb: 1536 };
      return HttpResponse.json({ instance, changeRequest, warnings: [] }, { status: 202 });
    }),
  );
  return sent;
}

describe('EditInstanceDialog', () => {
  it('sends only what has changed, based on what the user has seen', async () => {
    const sent = acceptChanges();
    answerWith([{ code: 'rolling_restart', message: 'Pods will be replaced one at a time.' }]);
    const { user, dialog } = await edit();
    const submit = dialog.getByRole('button', { name: 'Submit change' });
    expect(submit).toBeDisabled();
    expect(dialog.getByText(/^Nothing yet/)).toBeVisible();
    const memory = dialog.getByRole('spinbutton', { name: 'Memory per pod' });
    await user.clear(memory);
    await user.type(memory, '2048');
    await user.type(dialog.getByRole('textbox', { name: 'Reason (optional)' }), 'Sale');
    expect(await dialog.findByText('Pods will be replaced one at a time.')).toBeVisible();
    expect(dialog.getByText(/must be approved before it is applied/)).toBeVisible();
    await user.click(submit);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(sent).toEqual([{ body: { memoryMb: 2048, reason: 'Sale' }, etag: '"9f2c"' }]);
    expect(screen.getByText('The change to orders-cache is on its way')).toBeVisible();
  });

  it('shows the open change at once', async () => {
    const openChangeRequest = { id: creation.id, type: 'update', status: 'pr_open' } as const;
    server.use(
      http.put('/api/v1/instances/:id', () =>
        HttpResponse.json(
          {
            instance: { ...redisInstance, openChangeRequest },
            changeRequest: updateRequest,
            warnings: [],
          },
          { status: 202 },
        ),
      ),
    );
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('button', { name: '5' }));
    await waitFor(() => {
      expect(dialog.getByRole('button', { name: 'Submit change' })).toBeEnabled();
    });
    await user.click(dialog.getByRole('button', { name: 'Submit change' }));
    expect(await screen.findByText(/is waiting for its pull request/)).toBeInTheDocument();
  });

  it('shows the settings, and changes the team without the cost center', async () => {
    const sent = acceptChanges();
    server.use(
      http.get('/api/v1/teams', () => HttpResponse.json({ items: [paymentsTeam, searchTeam] })),
    );
    const { user, dialog } = await edit();
    expect(dialog.getByRole('button', { name: 'Advanced configuration (1)' })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    await choose(user, dialog.getByRole('combobox', { name: 'Team' }), 'Search');
    await waitFor(() => {
      expect(dialog.getByRole('button', { name: 'Submit change' })).toBeEnabled();
    });
    await user.click(dialog.getByRole('button', { name: 'Submit change' }));
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ teamId: searchTeam.id });
    });
  });

  it('shows what cannot be changed', async () => {
    const { dialog } = await edit();
    const basics = within(dialog.getByRole('region', { name: 'Basics' }));
    for (const text of ['orders-cache', 'Redis', 'East US']) {
      expect(basics.getByText(text)).toBeVisible();
    }
    expect(basics.getByText(/^These cannot be changed/)).toBeVisible();
    expect(basics.queryByRole('textbox')).toBeNull();
  });

  it('offers newer versions only', async () => {
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('combobox', { name: 'Version' }));
    expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual([
      '8.2.1 (now)',
      '8.12.0 (recommended)',
    ]);
  });

  it('keeps what is no longer offered', async () => {
    server.use(
      http.get('/api/v1/teams', () =>
        HttpResponse.json({ items: [{ ...paymentsTeam, active: false }] }),
      ),
      http.get('/api/v1/catalog/cost-centers', () => HttpResponse.json({ items: [] })),
    );
    const { dialog } = await edit({ ...redisInstance, desiredSpec: withReplicas(7) });
    expect(dialog.getByRole('combobox', { name: 'Team' })).toHaveTextContent('Payments');
    expect(dialog.getByRole('combobox', { name: 'Cost center' })).toHaveTextContent('CC-4411');
    expect(dialog.getByRole('button', { name: '7' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('insists that the user knows about another protocol', async () => {
    const sent = acceptChanges();
    answerWith([
      { code: 'tls_protocol_change', message: 'Clients must connect without TLS from then on.' },
    ]);
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('switch', { name: 'TLS' }));
    const consent = await dialog.findByRole('checkbox', {
      name: 'The clients are prepared for this',
    });
    const submit = dialog.getByRole('button', { name: 'Submit change' });
    expect(submit).toBeDisabled();
    await user.click(consent);
    await user.click(submit);
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ tls: false, acknowledgeTlsChange: true });
    });
  });

  it('insists that the user knows that the data is lost', async () => {
    const sent = acceptChanges();
    answerWith([{ code: 'data_loss', message: 'All data of the instance will be lost.' }]);
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('button', { name: '5' }));
    const consent = await dialog.findByRole('checkbox', {
      name: 'The data is not needed any more',
    });
    const submit = dialog.getByRole('button', { name: 'Submit change' });
    expect(submit).toBeDisabled();
    await user.click(consent);
    await user.click(submit);
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ replicas: 5, acknowledgeDataLoss: true });
    });
  });

  it('can overwrite what was edited by hand, even without another change', async () => {
    const sent = acceptChanges();
    const asked = answerWith([
      { code: 'manual_edits_overwritten', message: 'What was edited by hand will be lost.' },
    ]);
    const { user, dialog } = await edit({ ...redisInstance, manifestDrift: true });
    const consent = await dialog.findByRole('checkbox', {
      name: 'Overwrite what was edited by hand',
    });
    expect(asked).toEqual([{}]);
    const submit = dialog.getByRole('button', { name: 'Submit change' });
    expect(submit).toBeDisabled();
    await user.click(consent);
    await user.click(submit);
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ overwriteManualEdits: true });
    });
  });

  it('does not submit before the consequences are known', async () => {
    let answer: (() => void) | undefined;
    server.use(
      http.post('/api/v1/instances/:id/validate', async () => {
        await new Promise<void>((resolve) => {
          answer = resolve;
        });
        return HttpResponse.json({ valid: true, fields: [], derived: derivedRedis, warnings: [] });
      }),
    );
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('button', { name: '5' }));
    const submit = dialog.getByRole('button', { name: 'Submit change' });
    await waitFor(() => {
      expect(answer).toBeDefined();
    });
    expect(submit).toBeDisabled();
    answer?.();
    await waitFor(() => {
      expect(submit).toBeEnabled();
    });
    // The answer about one change says nothing about the next, not even before it is asked for.
    answer = undefined;
    await user.click(dialog.getByRole('switch', { name: 'TLS' }));
    expect(submit).toBeDisabled();
    await waitFor(() => {
      expect(answer).toBeDefined();
    });
    expect(submit).toBeDisabled();
  });

  it('marks what the Portal refuses', async () => {
    answerWith([], {
      valid: false,
      fields: [{ field: 'memoryMb', code: 'x', message: 'must be less' }],
    });
    const { user, dialog } = await edit();
    const memory = dialog.getByRole('spinbutton', { name: 'Memory per pod' });
    await user.clear(memory);
    await user.type(memory, '2048');
    await user.tab();
    expect(await dialog.findByText('Must be less')).toBeVisible();
    expect(memory).toBeInvalid();
    expect(dialog.getByRole('button', { name: 'Submit change' })).toBeDisabled();
  });

  it('begins again if somebody else was faster', async () => {
    const latest = {
      ...redisInstance,
      desiredSpecEtag: '"new"',
      desiredSpec: withReplicas(5),
    };
    server.use(
      http.put('/api/v1/instances/:id', () =>
        problem(412, 'precondition_failed', 'Somebody else has changed the instance'),
      ),
    );
    const { user, dialog } = await edit();
    await choose(user, dialog.getByRole('combobox', { name: 'Version' }), '8.12.0 (recommended)');
    const submit = dialog.getByRole('button', { name: 'Submit change' });
    await waitFor(() => {
      expect(submit).toBeEnabled();
    });
    await user.click(submit);
    expect(await dialog.findByText('Somebody else has changed the instance')).toBeVisible();
    server.use(http.get(`/api/v1/instances/${redisInstance.id}`, () => HttpResponse.json(latest)));
    const sent = acceptChanges();
    await user.click(dialog.getByRole('button', { name: 'Reload' }));
    await waitFor(() => {
      expect(dialog.getByRole('button', { name: '5' })).toHaveAttribute('aria-pressed', 'true');
    });
    expect(dialog.getByRole('combobox', { name: 'Version' })).toHaveTextContent('8.2.1 (now)');
    await user.click(dialog.getByRole('button', { name: '3' }));
    await waitFor(() => {
      expect(dialog.getByRole('button', { name: 'Submit change' })).toBeEnabled();
    });
    await user.click(dialog.getByRole('button', { name: 'Submit change' }));
    await waitFor(() => {
      expect(sent).toEqual([{ body: { replicas: 3 }, etag: '"new"' }]);
    });
  });

  it('keeps what the user has entered when the instance is updated behind it', async () => {
    const { user, dialog, queryClient } = await edit();
    await user.click(dialog.getByRole('button', { name: '5' }));
    queryClient.setQueryData(queryKeys.instances.detail(redisInstance.id), {
      ...redisInstance,
      desiredSpecEtag: '"new"',
      permissions: { ...redisInstance.permissions, update: false },
    });
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Edit', hidden: true })).toBeNull();
    });
    expect(dialog.getByRole('button', { name: '5' })).toHaveAttribute('aria-pressed', 'true');
  });

  it('says that nothing had to be done', async () => {
    acceptChanges(null);
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('button', { name: '5' }));
    await waitFor(() => {
      expect(dialog.getByRole('button', { name: 'Submit change' })).toBeEnabled();
    });
    await user.click(dialog.getByRole('button', { name: 'Submit change' }));
    expect(await screen.findByText('orders-cache is already like that')).toBeVisible();
  });

  it('leaves the volumes of Dragonfly alone', async () => {
    const sent = acceptChanges();
    const { user, dialog } = await edit({
      ...redisInstance,
      engine: 'dragonfly',
      version: '1.40.0',
      desiredSpec: {
        ...withReplicas(2),
        engine: 'dragonfly',
        version: '1.40.0',
        dragonfly: {
          shards: 2,
          snapshot: { cron: '', storageGb: 3, storageClassName: 's' },
          tiering: { storageGb: 6, storageClassName: 's' },
        },
      },
    });
    for (const name of ['Snapshots', 'Tiering']) {
      expect(dialog.getByRole('switch', { name })).toBeDisabled();
    }
    expect(dialog.getByRole('spinbutton', { name: 'Snapshot storage per pod' })).toBeDisabled();
    expect(dialog.getByRole('spinbutton', { name: 'Tiering storage per pod' })).toBeDisabled();
    await choose(user, dialog.getByRole('combobox', { name: 'Schedule' }), 'Every hour');
    await waitFor(() => {
      expect(dialog.getByRole('button', { name: 'Submit change' })).toBeEnabled();
    });
    await user.click(dialog.getByRole('button', { name: 'Submit change' }));
    await waitFor(() => {
      expect(sent[0]?.body).toEqual({ dragonfly: { snapshotCron: '0 * * * *' } });
    });
  });

  it('does not offer tiering to an instance without it', async () => {
    const { dialog } = await edit({
      ...redisInstance,
      engine: 'dragonfly',
      desiredSpec: { ...withReplicas(2), engine: 'dragonfly', dragonfly: { shards: 1 } },
    });
    const durability = within(dialog.getByRole('region', { name: 'Durability' }));
    expect(durability.getByRole('switch', { name: 'Snapshots' })).not.toBeChecked();
    expect(durability.queryByRole('switch', { name: 'Tiering' })).toBeNull();
  });

  it('forgets everything when it is closed', async () => {
    const { user, dialog } = await edit();
    await user.click(dialog.getByRole('button', { name: '5' }));
    await user.click(dialog.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    const again = within(await screen.findByRole('dialog'));
    expect(await again.findByRole('button', { name: '3' })).toHaveAttribute('aria-pressed', 'true');
  });
});

describe('the Edit button', () => {
  it('is only for those who may', async () => {
    server.use(
      http.get('/api/v1/instances/:id', () =>
        HttpResponse.json({
          ...redisInstance,
          permissions: {
            ...redisInstance.permissions,
            update: false,
            delete: false,
            rotateCredentials: false,
          },
        }),
      ),
    );
    renderRoutes(routes, `/instances/${redisInstance.id}?tab=configuration`);
    expect(await screen.findByRole('region', { name: 'Sizing' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'More actions' })).toBeNull();
  });

  it.each([
    ['awaiting_approval', true],
    ['merged', false],
  ] as const)('waits for an open change that is %s: %s', async (status, waits) => {
    const openChangeRequest = { id: creation.id, type: 'update', status } as const;
    server.use(
      http.get('/api/v1/instances/:id', () =>
        HttpResponse.json({ ...redisInstance, openChangeRequest }),
      ),
    );
    renderRoutes(routes, `/instances/${redisInstance.id}`);
    const button = await screen.findByRole('button', { name: 'Edit' });
    expect(button.hasAttribute('disabled')).toBe(waits);
  });
});

describe('the Configuration tab', () => {
  it('shows what the instance should be like and where that is written down', async () => {
    const links = { ...redisInstance.links, gitFile: 'https://git.example.com/file' };
    server.use(
      http.get('/api/v1/instances/:id', () => HttpResponse.json({ ...redisInstance, links })),
    );
    renderRoutes(routes, `/instances/${redisInstance.id}?tab=configuration`);
    const settings = await screen.findByRole('region', { name: 'Advanced configuration' });
    expect(within(settings).getByText('300')).toBeVisible();
    expect(screen.getByRole('link', { name: redisInstance.gitPath ?? '' })).toHaveAttribute(
      'href',
      'https://git.example.com/file',
    );
    expect(screen.getAllByRole('button', { name: 'Edit' })).toHaveLength(2);
  });

  it('explains why an unmanaged instance is read-only', async () => {
    renderRoutes(routes, `/instances/${dragonflyInstance.id}?tab=configuration`);
    expect(await screen.findByText('This instance is read-only here')).toBeVisible();
    expect(
      screen.getByText(/^Nanaki did not create it.*aks-prod has its definition\.$/),
    ).toBeVisible();
  });
});

function withReplicas(replicas: number) {
  if (redisInstance.desiredSpec === null) {
    throw new Error('the fixture has no spec');
  }
  return { ...redisInstance.desiredSpec, environment: productionEnvironment.name, replicas };
}
