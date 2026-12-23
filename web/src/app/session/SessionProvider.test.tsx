import { http, HttpResponse } from 'msw';
import { screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { csrfHeaders } from '@/api/client';
import type { Me } from '@/api/generated';
import { administrator, developer } from '@/test/fixtures/session';
import { problem } from '@/test/problem';
import { renderWithProviders } from '@/test/renderWithProviders';
import { server } from '@/test/server';
import { SessionProvider } from './SessionProvider';
import { leavePage } from './leavePage';
import { reloadPage } from './reloadPage';
import { useSession } from './useSession';

function Greeting() {
  return <p>Hello {useSession().user.name}</p>;
}

function show() {
  return renderWithProviders(
    <SessionProvider>
      <Greeting />
    </SessionProvider>,
  );
}

function answer(me: Me) {
  server.use(http.get('/api/v1/me', () => HttpResponse.json(me)));
}

/** The user comes back to this tab. */
function returnToTab() {
  document.dispatchEvent(new Event('visibilitychange', { bubbles: true }));
}

describe('SessionProvider', () => {
  beforeEach(() => {
    window.history.replaceState(null, '', '/');
  });

  it('provides the signed-in user, and the CSRF token to the client', async () => {
    show();
    expect(screen.getByLabelText('Loading')).toBeVisible();
    expect(await screen.findByText('Hello Devin Developer')).toBeVisible();
    expect(csrfHeaders('POST')).toEqual({ 'X-CSRF-Token': 'token-of-dev' });
  });

  it('sends everybody else to the login, and then back to the same page', async () => {
    window.history.replaceState(null, '', '/instances?engine=redis&page=2');
    server.use(http.get('/api/v1/me', () => problem(401, 'unauthenticated', 'Sign in')));
    show();
    await waitFor(() => {
      expect(leavePage).toHaveBeenCalledWith(
        '/auth/login?returnTo=%2Finstances%3Fengine%3Dredis%26page%3D2',
      );
    });
    expect(screen.getByLabelText('Loading')).toBeVisible();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says what is wrong if the Portal fails, and tries again', async () => {
    server.use(http.get('/api/v1/me', () => problem(500, 'internal', 'Internal error')));
    const { user } = show();
    expect(await screen.findByRole('alert')).toHaveTextContent('Internal error (request req-1)');
    expect(leavePage).not.toHaveBeenCalled();
    answer(developer);
    await user.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('Hello Devin Developer')).toBeVisible();
  });

  it('gets the new CSRF token after a login in another tab', async () => {
    show();
    await screen.findByText('Hello Devin Developer');
    answer({ ...developer, csrfToken: 'new' });
    returnToTab();
    await waitFor(() => {
      expect(csrfHeaders('POST')).toEqual({ 'X-CSRF-Token': 'new' });
    });
    expect(reloadPage).not.toHaveBeenCalled();
  });

  it('starts afresh if somebody else has signed in in another tab', async () => {
    show();
    await screen.findByText('Hello Devin Developer');
    answer(administrator);
    returnToTab();
    await waitFor(() => {
      expect(reloadPage).toHaveBeenCalled();
    });
    expect(screen.queryByText('Hello Ada Admin')).toBeNull();
    // Nothing of this page may be sent in the other user's name.
    expect(csrfHeaders('POST')).toEqual({ 'X-CSRF-Token': 'token-of-dev' });
  });
});
