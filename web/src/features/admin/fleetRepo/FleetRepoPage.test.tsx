import { screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { GitOpsStatus } from '@/api/generated';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { gitOpsStatus } from '@/test/fixtures/admin';
import { record } from '@/test/record';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';

beforeEach(asAdministrator);

function answerWith(change: Partial<GitOpsStatus>) {
  server.use(
    http.get('/api/v1/admin/gitops/status', () =>
      HttpResponse.json({ ...gitOpsStatus, ...change }),
    ),
  );
}

describe('FleetRepoPage', () => {
  it('shows that the Portal is up to date', async () => {
    renderRoutes(routes, '/admin/fleet-repo');
    expect(await screen.findByText('Bitbucket Data Center')).toBeVisible();
    expect(screen.getByText('PLAT/fleet')).toBeVisible();
    expect(screen.getByText('This commit')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says what is wrong', async () => {
    answerWith({
      indexedCommit: 'aaaa',
      lastError: 'connection refused',
      lastVetoReason: 'needs two approvals',
      lastVetoAt: '2026-07-30T11:00:00Z',
      warnings: [],
    });
    renderRoutes(routes, '/admin/fleet-repo');
    const [error, veto] = await screen.findAllByRole('alert');
    expect(error).toHaveTextContent('could not look for changes: connection refused');
    expect(veto).toHaveTextContent('needs two approvals');
    expect(screen.getByText('An earlier commit, aaaa')).toBeVisible();
    expect(screen.getByText('Every file is in order.')).toBeVisible();
  });

  it('reads the whole repository again', async () => {
    const sent = record('post', '/admin/gitops/reindex', new HttpResponse(null, { status: 202 }));
    const { user } = renderRoutes(routes, '/admin/fleet-repo');
    const button = await screen.findByRole('button', { name: 'Re-index now' });
    await screen.findByText('This commit');
    answerWith({ indexedCommit: null });
    await user.click(button);
    expect(await screen.findByText('The Portal is reading the whole repository.')).toBeVisible();
    expect(sent).toHaveLength(1);
  });

  it('dismisses a warning', async () => {
    const path = '/admin/gitops/warnings/:id/resolve';
    const sent = record('post', path, new HttpResponse(null, { status: 204 }));
    const { user } = renderRoutes(routes, '/admin/fleet-repo');
    const name = 'Resolve: clusters/aks-prod/redis/broken.yaml';
    const button = await screen.findByRole('button', { name });
    answerWith({ warnings: [] });
    await user.click(button);
    await waitFor(() => {
      expect(screen.getByText('Every file is in order.')).toBeVisible();
    });
    expect(sent[0]?.path).toBe(path.replace(':id', gitOpsStatus.warnings[0]?.id ?? ''));
  });
});
