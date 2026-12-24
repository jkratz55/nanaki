import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { InstanceDetail } from '@/api/generated';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { paymentsTeam, platformCostCenter, searchTeam } from '@/test/fixtures/catalog';
import { dragonflyInstance, redisInstance } from '@/test/fixtures/instance';
import { problem } from '@/test/problem';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const unassigned: InstanceDetail = {
  ...dragonflyInstance,
  permissions: { ...dragonflyInstance.permissions, assignTeam: true },
};
const team = { ...searchTeam, active: true, defaultCostCenter: platformCostCenter };
const platform = `${platformCostCenter.code} · ${platformCostCenter.name}`;
const path = '/instances/:id/assignment';

beforeEach(asAdministrator);

async function show(instance: InstanceDetail) {
  server.use(
    http.get(`/api/v1/instances/${instance.id}`, () => HttpResponse.json(instance)),
    http.get('/api/v1/teams', () =>
      HttpResponse.json({
        items: [team, { ...paymentsTeam, id: 'x', name: 'Old', active: false }],
      }),
    ),
  );
  const view = renderRoutes(routes, `/instances/${instance.id}`);
  await view.user.click(await screen.findByRole('button', { name: 'More actions' }));
  return view;
}

async function open(instance: InstanceDetail) {
  const view = await show(instance);
  await view.user.click(screen.getByRole('menuitem', { name: 'Assign team' }));
  const title = `Assign ${instance.name} to a team`;
  const dialog = within(await screen.findByRole('dialog', { name: title }));
  return { ...view, dialog, assign: dialog.getByRole('button', { name: 'Assign' }) };
}

describe('AssignTeamDialog', () => {
  it('gives an instance that nobody owns to a team', async () => {
    const sent = record('put', path, { ...unassigned, team: { ...team } });
    const { user, dialog, assign } = await open(unassigned);
    expect(assign).toBeDisabled();
    const field = dialog.getByRole('combobox', { name: 'Team' });
    await user.click(field);
    const offered = within(await screen.findByRole('listbox')).getAllByRole('option');
    expect(offered.map(({ textContent }) => textContent)).toEqual([
      'Nobody, unless the instance has a label that says so',
      team.name,
    ]);
    await user.click(screen.getByRole('option', { name: team.name }));
    // The one that the team usually has.
    expect(dialog.getByRole('combobox', { name: 'Cost center' })).toHaveTextContent(platform);
    await user.click(assign);
    expect(await screen.findByText(`sessions belongs to ${team.name} now`)).toBeVisible();
    expect(sent).toEqual([
      {
        path: `/instances/${unassigned.id}/assignment`,
        body: { teamId: team.id, costCenterId: platformCostCenter.id },
      },
    ]);
  });

  it('takes an instance away from a team, even one that is not offered any more', async () => {
    const owned = { ...unassigned, team: { id: 'x', slug: 'old', name: 'Old' } };
    const sent = record('put', path, unassigned);
    const { user, dialog, assign } = await open(owned);
    const field = dialog.getByRole('combobox', { name: 'Team' });
    expect(field).toHaveTextContent('Old');
    await choose(user, field, 'Nobody, unless the instance has a label that says so');
    await user.click(assign);
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ teamId: null }]);
    });
    expect(await screen.findByText('sessions belongs to nobody now')).toBeVisible();
  });

  it('says why it did not work', async () => {
    record(
      'put',
      path,
      problem(422, 'validation_failed', 'The request is invalid.', {
        fields: [{ field: 'teamId', code: 'unknown_team', message: 'must be an active team' }],
      }),
    );
    const { user, dialog, assign } = await open(unassigned);
    await choose(user, dialog.getByRole('combobox', { name: 'Team' }), team.name);
    await user.click(assign);
    expect(await dialog.findByText('Must be an active team')).toBeVisible();
  });

  it('is only for instances that Nanaki does not manage', async () => {
    await show(redisInstance);
    expect(screen.getByRole('menuitem', { name: 'Delete' })).toBeVisible();
    expect(screen.queryByRole('menuitem', { name: 'Assign team' })).toBeNull();
  });
});
