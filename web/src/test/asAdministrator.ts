import { http, HttpResponse } from 'msw';
import { administrator } from './fixtures/session';
import { server } from './server';

/** Lets the administrator be signed in. */
export function asAdministrator(): void {
  server.use(http.get('/api/v1/me', () => HttpResponse.json(administrator)));
}
