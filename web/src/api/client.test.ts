import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { server } from '@/test/server';
import { problem } from '@/test/problem';
import { ApiError } from './ApiError';
import { configureClient, setCsrfToken } from './client';
import { client } from './generated/client.gen';
import { createTeam, getMe, listTeams } from './generated';

const teams = '/api/v1/teams';
const newTeam = { body: { slug: 'payments', name: 'Payments' } };

async function errorOf(request: Promise<unknown>): Promise<ApiError> {
  const error: unknown = await request.catch((cause: unknown) => cause);
  expect(error).toBeInstanceOf(ApiError);
  return error as ApiError;
}

describe('configureClient', () => {
  it('sends the CSRF token with changes only', async () => {
    const tokens: (string | null)[] = [];
    server.use(
      http.all(teams, ({ request }) => {
        tokens.push(request.headers.get('X-CSRF-Token'));
        return HttpResponse.json({});
      }),
    );
    setCsrfToken('secret');
    await listTeams();
    await createTeam(newTeam);
    expect(tokens).toEqual([null, 'secret']);
  });

  it('returns the content of the answer', async () => {
    await expect(getMe()).resolves.toMatchObject({ user: { name: 'Devin Developer' } });
  });

  it('throws what the Portal says is wrong', async () => {
    const fields = [{ field: 'slug', code: 'taken', message: 'Already in use' }];
    server.use(http.post(teams, () => problem(422, 'validation_failed', 'Not valid', { fields })));
    const error = await errorOf(createTeam(newTeam));
    expect(error).toMatchObject({
      status: 422,
      code: 'validation_failed',
      message: 'Not valid',
      fields,
      requestId: 'req-1',
      isTransient: false,
    });
  });

  it('understands that the Portal cannot be reached', async () => {
    server.use(http.get(teams, () => HttpResponse.error()));
    const error = await errorOf(listTeams());
    expect(error).toMatchObject({ status: 0, code: 'unreachable', isTransient: true });
  });

  it.each([
    ['a page', new HttpResponse('<h1>Bad gateway</h1>', { status: 502 })],
    ['other JSON', HttpResponse.json({ error: 'bad gateway' }, { status: 502 })],
    ['nothing', new HttpResponse(null, { status: 502 })],
  ])('understands %s from a gateway', async (_, answer) => {
    server.use(http.get(teams, () => answer));
    const error = await errorOf(listTeams());
    expect(error).toMatchObject({ status: 502, code: 'unexpected', isTransient: true });
    expect(error.message).toContain('502');
  });

  it('reports that the user is not signed in, and nothing else', async () => {
    const onUnauthenticated = vi.fn();
    const { baseUrl } = client.getConfig();
    configureClient(onUnauthenticated);
    client.setConfig({ ...(baseUrl !== undefined && { baseUrl }) });
    server.use(http.get(teams, () => problem(403, 'forbidden', 'No')));
    await errorOf(listTeams());
    expect(onUnauthenticated).not.toHaveBeenCalled();
    server.use(http.get(teams, () => problem(401, 'unauthenticated', 'Sign in')));
    await errorOf(listTeams());
    expect(onUnauthenticated).toHaveBeenCalledOnce();
  });

  it('does not take a cancelled request for a failure', async () => {
    const cancel = new AbortController();
    const request = listTeams({ signal: cancel.signal });
    cancel.abort();
    await expect(request).rejects.toMatchObject({ name: 'AbortError' });
  });
});
