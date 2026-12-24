import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import type { TeamDetail } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { paymentsTeam, searchCostCenter } from '@/test/fixtures/catalog';
import { administrator, developer } from '@/test/fixtures/session';
import { problem } from '@/test/problem';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const nadia = {
  userId: '01a2a330-0000-7000-8000-000000000003',
  email: 'nadia@example.com',
  // She has never signed in.
  name: '',
  role: 'member',
  pending: true,
} as const;

const team: TeamDetail = {
  ...paymentsTeam,
  members: [
    {
      userId: developer.user.id,
      email: 'dev@example.com',
      name: 'Devin Developer',
      role: 'owner',
      pending: false,
    },
    nadia,
  ],
};
const members = `/teams/${team.id}/members`;

/** Shows a team, whose members change as soon as the test says so. */
function show(change: Partial<TeamDetail> = {}) {
  let current = { ...team, ...change };
  server.use(http.get('/api/v1/teams/:id', () => HttpResponse.json(current)));
  return {
    ...renderRoutes(routes, `/teams/${team.id}`),
    become: (next: Partial<TeamDetail>) => {
      current = { ...current, ...next };
    },
  };
}

const row = (name: string) => screen.findByRole('row', { name: new RegExp(name) });

describe('TeamPage', () => {
  it('shows the team and who is in it', async () => {
    show();
    expect(await row('Devin Developer')).toHaveTextContent('dev@example.comOwner');
    expect(await row('nadia@example.com')).toHaveTextContent(
      'nadia@example.comPendingnadia@example.comMember',
    );
    expect(screen.getByRole('link', { name: '1' })).toHaveAttribute(
      'href',
      `/instances?team=${team.id}`,
    );
    // Only administrators change the team itself.
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
  });

  it('shows members no controls', async () => {
    show({ myRole: 'member' });
    await row('nadia@example.com');
    expect(screen.queryByRole('button', { name: 'Add member' })).toBeNull();
    expect(screen.queryByRole('columnheader', { name: 'Actions' })).toBeNull();
    expect(screen.queryByRole('button', { name: /^Remove/ })).toBeNull();
  });

  it('adds a member by their e-mail address', async () => {
    const sent = record('post', members, { ...nadia, email: 'eve@example.com' });
    const { user } = show();
    await user.click(await screen.findByRole('button', { name: 'Add member' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Add a member to Payments' }));
    const email = dialog.getByRole('textbox', { name: 'E-mail address' });
    const submit = dialog.getByRole('button', { name: 'Add member' });
    await user.type(email, 'eve');
    await user.click(submit);
    expect(email).toHaveAccessibleDescription('Enter an e-mail address');
    await user.clear(email);
    await user.type(email, 'Nadia@example.com');
    expect(email).toHaveAccessibleDescription('Is in the team already');
    await user.clear(email);
    await user.type(email, 'eve@example.com');
    await choose(user, dialog.getByRole('combobox', { name: 'Role' }), 'Owner');
    await user.click(submit);
    expect(await screen.findByText('Added eve@example.com to Payments')).toBeVisible();
    expect(sent).toEqual([{ path: members, body: { email: 'eve@example.com', role: 'owner' } }]);
  });

  it('makes a member an owner', async () => {
    const sent = record('patch', `${members}/:userId`, { ...nadia, role: 'owner' });
    const { user, become } = show();
    await user.click(await screen.findByRole('button', { name: 'Make owner: nadia@example.com' }));
    become({ members: [...team.members.slice(0, 1), { ...nadia, role: 'owner' }] });
    await user.click(await screen.findByRole('button', { name: 'Make owner' }));
    expect(await screen.findByText('nadia@example.com is now an owner of Payments')).toBeVisible();
    expect(sent).toEqual([{ path: `${members}/${nadia.userId}`, body: { role: 'owner' } }]);
    await waitFor(async () => {
      expect(await row('nadia@example.com')).toHaveTextContent('Owner');
    });
  });

  it('warns owners who give up their role, and says why it is refused', async () => {
    const refusal = 'The team needs an owner.';
    record('patch', `${members}/:userId`, problem(409, 'invalid_state', refusal));
    const { user } = show();
    await user.click(await screen.findByRole('button', { name: 'Make member: dev@example.com' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Make this owner a member?' }));
    expect(dialog.getByText(/This is you: only another owner can undo it/)).toBeVisible();
    await user.click(dialog.getByRole('button', { name: 'Make member' }));
    expect(await dialog.findByText(refusal)).toBeVisible();
  });

  it('removes a member', async () => {
    const sent = record('delete', `${members}/:userId`, new HttpResponse(null, { status: 204 }));
    const { user, become, router } = show();
    await user.click(await screen.findByRole('button', { name: 'Remove: nadia@example.com' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Remove nadia@example.com from Payments?',
    });
    expect(dialog).toHaveTextContent('They will no longer see the instances');
    become({ members: team.members.slice(0, 1) });
    await user.click(within(dialog).getByRole('button', { name: 'Remove member' }));
    expect(await screen.findByText('Removed nadia@example.com from Payments')).toBeVisible();
    expect(sent.map(({ path }) => path)).toEqual([`${members}/${nadia.userId}`]);
    await waitFor(() => {
      expect(screen.queryByRole('row', { name: /nadia@example.com/ })).toBeNull();
    });
    expect(router.state.location.pathname).toBe(`/teams/${team.id}`);
  });

  it('leaves the page with those who remove themselves', async () => {
    record('delete', `${members}/:userId`, new HttpResponse(null, { status: 204 }));
    const { user, router } = show();
    await user.click(await screen.findByRole('button', { name: 'Remove: dev@example.com' }));
    expect(await screen.findByText(/you will no longer see the team/)).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Remove member' }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/teams');
    });
  });

  it('keeps administrators on the page when they remove themselves', async () => {
    asAdministrator();
    const { user: ada } = administrator;
    const self = { userId: ada.id, email: ada.email, name: ada.name, role: 'member' } as const;
    record('delete', `${members}/:userId`, new HttpResponse(null, { status: 204 }));
    const { user, router } = show({ members: [...team.members, { ...self, pending: false }] });
    await user.click(await screen.findByRole('button', { name: `Remove: ${ada.email}` }));
    await user.click(await screen.findByRole('button', { name: 'Remove member' }));
    expect(await screen.findByText(`Removed ${ada.name} from Payments`)).toBeVisible();
    expect(router.state.location.pathname).toBe(`/teams/${team.id}`);
  });

  it('lets administrators change the team, and sends only what has changed', async () => {
    asAdministrator();
    const sent = record('patch', '/teams/:id', team);
    const { user } = show({ myRole: null });
    expect(await screen.findByRole('button', { name: 'Add member' })).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Edit' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Edit Payments' }));
    expect(dialog.getByRole('textbox', { name: 'Identifier' })).toBeDisabled();
    const costCenter = dialog.getByRole('combobox', { name: 'Default cost center' });
    await choose(user, costCenter, 'CC-5500 · Search');
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent).toEqual([
        { path: `/teams/${team.id}`, body: { defaultCostCenterId: searchCostCenter.id } },
      ]);
    });
  });

  it('leaves alone what somebody else changes while the dialog is open', async () => {
    asAdministrator();
    const sent = record('patch', '/teams/:id', team);
    const { user, queryClient } = show({});
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    await screen.findByRole('dialog', { name: 'Edit Payments' });
    server.use(
      http.get('/api/v1/teams/:id', () =>
        HttpResponse.json({ ...team, name: 'Money', defaultCostCenter: null }),
      ),
    );
    await queryClient.invalidateQueries({ queryKey: queryKeys.teams.all });
    const dialog = within(await screen.findByRole('dialog', { name: 'Edit Money' }));
    await user.click(dialog.getByRole('switch', { name: 'Active' }));
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ active: false }]);
    });
  });

  it('can take the default cost center away, and offers a retired one that the team has', async () => {
    asAdministrator();
    const sent = record('patch', '/teams/:id', team);
    const retired = {
      ...searchCostCenter,
      id: `${searchCostCenter.id.slice(0, -1)}e`,
      code: 'OLD',
    };
    const { user } = show({ defaultCostCenter: retired });
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    const costCenter = await screen.findByRole('combobox', { name: 'Default cost center' });
    expect(costCenter).toHaveTextContent('OLD · Search');
    await choose(user, costCenter, 'None');
    await user.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ defaultCostCenterId: null }]);
    });
  });
});
