import { http, HttpResponse } from 'msw';
import {
  dragonflyInstance,
  paymentsTeam,
  productionEnvironment,
  redisInstance,
} from '../fixtures/instance';
import { problem } from '../problem';

const instances = [redisInstance, dragonflyInstance];

/** There are two instances, to which nothing has happened, one environment and one team. */
export const instanceHandlers = [
  http.get('/api/v1/instances', () =>
    HttpResponse.json({ items: instances, page: 1, pageSize: 25, total: instances.length }),
  ),
  http.get('/api/v1/instances/:id', ({ params }) => {
    const instance = instances.find(({ id }) => id === params['id']);
    return instance === undefined
      ? problem(404, 'not_found', 'There is no such instance')
      : HttpResponse.json(instance);
  }),
  http.get('/api/v1/instances/:id/activity', () =>
    HttpResponse.json({ items: [], page: 1, pageSize: 25, total: 0 }),
  ),
  http.get('/api/v1/catalog/environments', () =>
    HttpResponse.json({ items: [productionEnvironment] }),
  ),
  http.get('/api/v1/teams', () => HttpResponse.json({ items: [paymentsTeam] })),
];
