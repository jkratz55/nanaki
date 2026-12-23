import { http, HttpResponse } from 'msw';

/** There are no change requests. */
export const changeHandlers = [
  http.get('/api/v1/change-requests', () =>
    HttpResponse.json({ items: [], page: 1, pageSize: 1, total: 0 }),
  ),
];
