import { http, HttpResponse } from 'msw';
import { developer } from '../fixtures/session';

/** Dev is signed in, and can sign out. */
export const sessionHandlers = [
  http.get('/api/v1/me', () => HttpResponse.json(developer)),
  http.post('/auth/logout', () =>
    HttpResponse.json({ logoutUrl: 'https://id.example.com/logout' }),
  ),
];
