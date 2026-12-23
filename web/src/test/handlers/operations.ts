import { http, HttpResponse } from 'msw';
import { capabilities, metrics } from '../fixtures/operation';

/** Nothing has been done to the instances yet, but they were measured. */
export const operationHandlers = [
  http.get('/api/v1/capabilities', () => HttpResponse.json(capabilities)),
  http.get('/api/v1/instances/:id/operations', () =>
    HttpResponse.json({ items: [], page: 1, pageSize: 50, total: 0 }),
  ),
  http.get('/api/v1/instances/:id/metrics', () => HttpResponse.json(metrics)),
];
