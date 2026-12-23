import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { paymentsTeam, platformCostCenter, searchTeam } from '@/test/fixtures/catalog';
import { problem } from '@/test/problem';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const list = (items: unknown[]) => {
  server.use(http.get('/api/v1/teams', () => HttpResponse.json({ items })));
};

describe('TeamsPage', () => {
  it('lists the teams with their sizes', async () => {
    list([
      { ...paymentsTeam, memberCount: 4, instanceCount: 7 },
      { ...searchTeam, defaultCostCenter: null, active: false, myRole: null },
    ]);
    renderRoutes(routes, '/teams');
    const link = await screen.findByRole('link', { name: 'Payments' });
    expect(link).toHaveAttribute('href', `/teams/${paymentsTeam.id}`);
    const [, first, second] = screen.getAllByRole('row');
    expect(first).toHaveTextContent('PaymentspaymentsOwnerCC-4411 · Payments Platform47Active');
    expect(second).toHaveTextContent('Searchsearch––11Inactive');
    expect(screen.queryByRole('button', { name: 'New team' })).toBeNull();
  });

  it('says what to do without a team', async () => {
    list([]);
    renderRoutes(routes, '/teams');
    expect(await screen.findByText('You are not in a team yet')).toBeVisible();
  });

  it('lets administrators create a team', async () => {
    asAdministrator();
    const sent = record('post', '/teams', searchTeam);
    const { user } = renderRoutes(routes, '/teams');
    await user.click(await screen.findByRole('button', { name: 'New team' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'New team' }));
    await user.type(dialog.getByRole('textbox', { name: 'Name' }), 'Search');
    await user.type(dialog.getByRole('textbox', { name: 'Identifier' }), 'Search!');
    await user.click(dialog.getByRole('button', { name: 'Create team' }));
    expect(dialog.getByRole('textbox', { name: 'Identifier' })).toBeInvalid();
    expect(sent).toEqual([]);
    await user.clear(dialog.getByRole('textbox', { name: 'Identifier' }));
    await user.type(dialog.getByRole('textbox', { name: 'Identifier' }), 'search');
    await choose(
      user,
      dialog.getByRole('combobox', { name: 'Default cost center' }),
      'CC-4411 · Payments Platform',
    );
    await user.click(dialog.getByRole('button', { name: 'Create team' }));
    expect(await screen.findByText('Created the team Search')).toBeVisible();
    expect(sent).toEqual([
      {
        path: '/teams',
        body: { name: 'Search', slug: 'search', defaultCostCenterId: platformCostCenter.id },
      },
    ]);
  });

  it('says that an identifier is taken', async () => {
    asAdministrator();
    record('post', '/teams', problem(409, 'name_taken', 'There is already a team "search".'));
    const { user } = renderRoutes(routes, '/teams');
    await user.click(await screen.findByRole('button', { name: 'New team' }));
    await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'Search');
    await user.type(screen.getByRole('textbox', { name: 'Identifier' }), 'search');
    await user.click(screen.getByRole('button', { name: 'Create team' }));
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('There is already a team "search".');
    });
  });
});
