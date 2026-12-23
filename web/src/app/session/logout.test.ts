import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { setCsrfToken } from '@/api/client';
import { problem } from '@/test/problem';
import { server } from '@/test/server';
import { leavePage } from './leavePage';
import { logout } from './logout';

describe('logout', () => {
  it('proves that it comes from this page, and goes on to the identity provider', async () => {
    let token: string | null = null;
    server.use(
      http.post('/auth/logout', ({ request }) => {
        token = request.headers.get('X-CSRF-Token');
        return HttpResponse.json({ logoutUrl: 'https://id.example.com/logout?hint=1' });
      }),
    );
    setCsrfToken('secret');
    await logout();
    expect(token).toBe('secret');
    expect(vi.mocked(leavePage).mock.calls).toEqual([['https://id.example.com/logout?hint=1']]);
  });

  it('is content if the session has already ended', async () => {
    server.use(http.post('/auth/logout', () => problem(401, 'unauthenticated', 'Sign in')));
    await logout();
    expect(vi.mocked(leavePage).mock.calls).toEqual([['/signed-out']]);
  });

  it.each([
    ['refuses', () => problem(403, 'csrf_failed', 'Reload the page'), 'Reload the page'],
    ['cannot be reached', () => HttpResponse.error(), 'cannot be reached'],
    ['answers nonsense', () => HttpResponse.json({}), 'unexpected'],
  ])('fails and stays here if the Portal %s', async (_, answer, message) => {
    server.use(http.post('/auth/logout', answer));
    await expect(logout()).rejects.toThrow(message);
    expect(leavePage).not.toHaveBeenCalled();
  });
});
