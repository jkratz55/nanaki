import { http, HttpResponse } from 'msw';
import {
  configKeys,
  derivedRedis,
  paymentsTeam,
  platformCostCenter,
  productionEnvironment,
  searchCostCenter,
  versions,
} from '../fixtures/catalog';

/** There are one environment and one team, and every request is fine. */
export const catalogHandlers = [
  http.get('/api/v1/catalog/environments', () =>
    HttpResponse.json({ items: [productionEnvironment] }),
  ),
  http.get('/api/v1/catalog/versions', () => HttpResponse.json({ items: versions })),
  http.get('/api/v1/catalog/cost-centers', () =>
    HttpResponse.json({ items: [platformCostCenter, searchCostCenter] }),
  ),
  http.get('/api/v1/catalog/config-keys', () => HttpResponse.json({ items: configKeys })),
  http.get('/api/v1/teams', () => HttpResponse.json({ items: [paymentsTeam] })),
  http.post('/api/v1/instances/validate', () =>
    HttpResponse.json({ valid: true, fields: [], derived: derivedRedis, warnings: [] }),
  ),
  http.post('/api/v1/instances/:id/validate', () =>
    HttpResponse.json({ valid: true, fields: [], derived: derivedRedis, warnings: [] }),
  ),
];
