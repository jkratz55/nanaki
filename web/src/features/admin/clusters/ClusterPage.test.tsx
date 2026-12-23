import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { agentToken, newCluster, productionCluster } from '@/test/fixtures/admin';
import { problem } from '@/test/problem';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

const secret = 'nka_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG';
const tokensPath = `/admin/clusters/${newCluster.id}/tokens`;

beforeEach(asAdministrator);

/** Opens the page of the cluster that is not used yet and asks for a token. */
async function createToken() {
  const sent = record('post', tokensPath, { ...agentToken, token: secret });
  const view = renderRoutes(routes, `/admin/clusters/${newCluster.id}`);
  await view.user.click(await screen.findByRole('button', { name: 'Create token' }));
  const form = within(await screen.findByRole('dialog', { name: 'New token for AKS test' }));
  await view.user.type(form.getByRole('textbox', { name: 'Description' }), ' First Agent ');
  await view.user.click(form.getByRole('button', { name: 'Create token' }));
  const dialog = await screen.findByRole('dialog', { name: 'The new token' });
  return { ...view, sent, dialog: within(dialog) };
}

describe('ClustersPage', () => {
  it('lists the clusters and what is wrong with them', async () => {
    renderRoutes(routes, '/admin/clusters');
    const link = await screen.findByRole('link', { name: 'AKS production' });
    expect(link).toHaveAttribute('href', `/admin/clusters/${productionCluster.id}`);
    const [, first, second] = screen.getAllByRole('row');
    expect(first).toHaveTextContent(/Connected.*East US.*3 \+ 1 unmanaged.*1\.2\.3.*Dragonfly/);
    expect(screen.getByTitle('Something is not in order')).toBeInTheDocument();
    expect(second).toHaveTextContent(/AKS test.*Never connected.*Unknown/);
  });

  it('adds a cluster and goes on to its page', async () => {
    const sent = record('post', '/admin/clusters', newCluster);
    const { user, router } = renderRoutes(routes, '/admin/clusters');
    await user.click(await screen.findByRole('button', { name: 'New cluster' }));
    await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'AKS test');
    await user.type(screen.getByRole('textbox', { name: 'Identifier' }), 'aks-test');
    await user.click(screen.getByRole('button', { name: 'Add cluster' }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe(`/admin/clusters/${newCluster.id}`);
    });
    expect(sent.map(({ body }) => body)).toEqual([
      { displayName: 'AKS test', name: 'aks-test', description: '' },
    ]);
  });
});

describe('ClusterPage', () => {
  it('shows a cluster in use, which cannot be deleted', async () => {
    renderRoutes(routes, `/admin/clusters/${productionCluster.id}`);
    expect(await screen.findByText(/does not watch the namespace "dragonfly"/)).toBeVisible();
    expect(screen.getByRole('link', { name: 'East US' })).toBeVisible();
    expect(screen.getByRole('button', { name: 'Edit' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull();
  });

  it('leads to a new environment for a cluster without one', async () => {
    renderRoutes(routes, `/admin/clusters/${newCluster.id}`);
    expect(await screen.findByRole('link', { name: 'None yet. Create one' })).toHaveAttribute(
      'href',
      `/admin/environments/new?cluster=${newCluster.id}`,
    );
  });

  it('sends only what has changed', async () => {
    const sent = record('patch', '/admin/clusters/:id', newCluster);
    const { user } = renderRoutes(routes, `/admin/clusters/${newCluster.id}`);
    await user.click(await screen.findByRole('button', { name: 'Edit' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Edit AKS test' }));
    expect(dialog.getByRole('textbox', { name: 'Identifier' })).toBeDisabled();
    await user.type(dialog.getByRole('textbox', { name: 'Description (optional)' }), 'For tests');
    await user.click(dialog.getByRole('button', { name: 'Save' }));
    await waitFor(() => {
      expect(sent.map(({ body }) => body)).toEqual([{ description: 'For tests' }]);
    });
  });

  it('deletes a cluster once its identifier was typed', async () => {
    const sent = record('delete', '/admin/clusters/:id', new HttpResponse(null, { status: 204 }));
    const { user, router } = renderRoutes(routes, `/admin/clusters/${newCluster.id}`);
    await user.click(await screen.findByRole('button', { name: 'Delete' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Delete AKS test?' }));
    const submit = dialog.getByRole('button', { name: 'Delete cluster' });
    expect(submit).toBeDisabled();
    await user.type(dialog.getByRole('textbox'), 'aks-test');
    await user.click(submit);
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/admin/clusters');
    });
    expect(sent.map(({ path }) => path)).toEqual([`/admin/clusters/${newCluster.id}`]);
  });
});

describe('agent tokens', () => {
  it('shows a new token until the user says that it is stored', async () => {
    const { user, sent, dialog } = await createToken();
    expect(sent).toEqual([{ path: tokensPath, body: { description: 'First Agent' } }]);
    expect(dialog.getByText(secret)).toBeVisible();
    expect(dialog.getByRole('region', { name: 'command' })).toHaveTextContent(
      `kubectl -n nanaki-system create secret generic nanaki-agent-token --from-literal=token=${secret}`,
    );
    const close = dialog.getByRole('button', { name: 'Close' });
    expect(close).toBeDisabled();
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: 'The new token' })).toBeVisible();
    await user.click(dialog.getByRole('checkbox', { name: 'I have stored this token' }));
    await user.click(close);
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(document.body.innerHTML).not.toContain(secret);
  });

  it('keeps a token in no cache and in no storage', async () => {
    const { queryClient } = await createToken();
    const cached = [
      ...queryClient.getQueryCache().getAll(),
      ...queryClient.getMutationCache().getAll(),
    ].map(({ state }) => state);
    expect(JSON.stringify(cached)).toContain('First Agent');
    expect(JSON.stringify(cached)).not.toContain(secret);
    expect(JSON.stringify([localStorage, sessionStorage])).not.toContain(secret);
  });

  it('shows no old token when another one is created', async () => {
    const { user, dialog } = await createToken();
    await user.click(dialog.getByRole('checkbox'));
    await user.click(dialog.getByRole('button', { name: 'Close' }));
    record('post', tokensPath, problem(409, 'invalid_state', 'Try again later.'));
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    await user.click(screen.getByRole('button', { name: 'Create token' }));
    const form = within(await screen.findByRole('dialog', { name: 'New token for AKS test' }));
    expect(form.getByRole('textbox', { name: 'Description' })).toHaveValue('');
    await user.type(form.getByRole('textbox', { name: 'Description' }), 'Second');
    await user.click(form.getByRole('button', { name: 'Create token' }));
    expect(await form.findByText('Try again later.')).toBeVisible();
    expect(screen.queryByText(secret)).toBeNull();
  });

  it('revokes a token, once', async () => {
    const sent = record(
      'delete',
      `${tokensPath}/:tokenId`,
      new HttpResponse(null, { status: 204 }),
    );
    const { user } = renderRoutes(routes, `/admin/clusters/${newCluster.id}`);
    await user.click(await screen.findByRole('button', { name: 'Revoke: Agent since July' }));
    const dialog = within(await screen.findByRole('dialog', { name: 'Revoke this token?' }));
    const revoked = { ...agentToken, revokedAt: '2026-07-30T12:00:00Z' };
    server.use(
      http.get(`/api/v1${tokensPath}`, () =>
        HttpResponse.json({ items: [revoked], page: 1, pageSize: 25, total: 1 }),
      ),
    );
    await user.click(dialog.getByRole('button', { name: 'Revoke token' }));
    expect(await screen.findByText('Revoked')).toBeVisible();
    expect(sent.map(({ path }) => path)).toEqual([`${tokensPath}/${agentToken.id}`]);
    // The page is hidden from everybody until the dialog is gone.
    expect(await screen.findByRole('button', { name: 'Create token' })).toBeVisible();
    expect(screen.queryByRole('button', { name: /^Revoke:/ })).toBeNull();
  });
});
