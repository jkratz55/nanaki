import { screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { AuditEntry } from '@/api/generated';
import { routes } from '@/app/router';
import { asAdministrator } from '@/test/asAdministrator';
import { choose } from '@/test/choose';
import { auditEntry } from '@/test/fixtures/admin';
import { renderRoutes } from '@/test/renderWithProviders';
import { server } from '@/test/server';
import { parseAuditView, toAuditQuery } from './auditView';

beforeEach(asAdministrator);

/** Answers with these entries, and records what is asked for. */
function answerWith(items: AuditEntry[], total = items.length) {
  const asked: Record<string, string>[] = [];
  server.use(
    http.get('/api/v1/admin/audit', ({ request }) => {
      asked.push(Object.fromEntries(new URL(request.url).searchParams));
      return HttpResponse.json({ items, page: 1, pageSize: 25, total });
    }),
  );
  return asked;
}

const queryOf = (address: string) => toAuditQuery(parseAuditView(new URLSearchParams(address)));

describe('toAuditQuery', () => {
  const paging = { page: 1, pageSize: 25 };

  it('includes the whole last day', () => {
    expect(queryOf('from=2026-02-27&until=2026-02-28')).toEqual({
      ...paging,
      from: '2026-02-27T00:00:00.000Z',
      to: '2026-03-01T00:00:00.000Z',
    });
  });

  it('ignores what makes no sense', () => {
    expect(
      queryOf('from=yesterday&until=0026-01-01&outcome=bad&team=1&instance=x&page=-1'),
    ).toEqual(paging);
  });
});

describe('AuditPage', () => {
  it('opens an entry to show everything about it', async () => {
    answerWith([auditEntry]);
    const { user } = renderRoutes(routes, '/admin/audit');
    const toggle = await screen.findByRole('button', { name: 'Details of operation.restart' });
    expect(screen.getAllByRole('row')).toHaveLength(2);
    expect(screen.getByRole('row', { name: /dev@example.com/ })).toHaveTextContent(
      'dev@example.comoperation.restartInstance orders-cacheSuccess',
    );
    await user.click(toggle);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByRole('region', { name: 'details' })).toHaveTextContent('{ "scope": "all" }');
    expect(screen.getByText('req-7')).toBeVisible();
    expect(screen.getByText('10.0.0.7')).toBeVisible();
    expect(screen.getByRole('link', { name: auditEntry.instanceId ?? '' })).toHaveAttribute(
      'href',
      `/instances/${auditEntry.instanceId ?? ''}`,
    );
  });

  it('can be narrowed down to an instance and back', async () => {
    const asked = answerWith([auditEntry]);
    const { user, router } = renderRoutes(routes, '/admin/audit?outcome=success');
    await user.click(await screen.findByRole('button', { name: 'Details of operation.restart' }));
    await user.click(screen.getByRole('button', { name: 'Everything about this instance' }));
    await waitFor(() => {
      expect(asked.at(-1)).toEqual({
        page: '1',
        pageSize: '25',
        instanceId: auditEntry.instanceId,
      });
    });
    const chip = screen.getByText('Only one instance').parentElement;
    expect(chip).not.toBeNull();
    await user.click(within(chip as HTMLElement).getByTestId('CancelIcon'));
    await waitFor(() => {
      expect(router.state.location.search).toBe('');
    });
  });

  it('filters by action, target and outcome', async () => {
    const asked = answerWith([auditEntry]);
    const { user } = renderRoutes(routes, '/admin/audit');
    await screen.findByRole('table', { name: 'Audit log' });
    await user.type(screen.getByRole('combobox', { name: 'Action' }), 'fleet.rei');
    await user.click(await screen.findByRole('option', { name: 'fleet.reindex' }));
    await choose(user, screen.getByRole('combobox', { name: 'About' }), 'Fleet repository');
    await choose(user, screen.getByRole('combobox', { name: 'Outcome' }), 'Denied');
    await waitFor(() => {
      expect(asked.at(-1)).toEqual({
        page: '1',
        pageSize: '25',
        action: 'fleet.reindex',
        targetType: 'fleet_repository',
        outcome: 'denied',
      });
    });
  });

  it('offers to show everything if nothing matches', async () => {
    answerWith([]);
    const { user, router } = renderRoutes(routes, '/admin/audit?actor=nobody&from=2026-07-01');
    await user.click(await screen.findByRole('button', { name: 'Show all entries' }));
    await waitFor(() => {
      expect(router.state.location.search).toBe('');
    });
    expect(await screen.findByText('There are no entries yet')).toBeVisible();
  });

  it('turns the pages', async () => {
    const asked = answerWith([auditEntry], 60);
    const { user } = renderRoutes(routes, '/admin/audit');
    await user.click(await screen.findByRole('button', { name: 'Go to next page' }));
    await waitFor(() => {
      expect(asked.at(-1)).toEqual({ page: '2', pageSize: '25' });
    });
  });
});
