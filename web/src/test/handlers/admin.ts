import { http, HttpResponse } from 'msw';
import {
  adminConfigKeys,
  adminCostCenter,
  adminVersions,
  agentToken,
  auditEntry,
  environment,
  gitOpsStatus,
  license,
  newCluster,
  productionCluster,
  users,
} from '../fixtures/admin';
import { problem } from '../problem';

function pageOf(items: object[]) {
  return HttpResponse.json({ items, page: 1, pageSize: 25, total: items.length });
}

const clusters = [productionCluster, newCluster];

/** What administrators see. Nothing prevents tests from asking as somebody else. */
export const adminHandlers = [
  http.get('/api/v1/admin/clusters', () => pageOf(clusters)),
  http.get('/api/v1/admin/clusters/:id', ({ params }) => {
    const cluster = clusters.find(({ id }) => id === params['id']);
    return cluster === undefined
      ? problem(404, 'not_found', 'There is no such cluster')
      : HttpResponse.json(cluster);
  }),
  http.get('/api/v1/admin/clusters/:id/tokens', () => pageOf([agentToken])),
  http.get('/api/v1/admin/environments', () => pageOf([environment])),
  http.get('/api/v1/admin/environments/:id', () => HttpResponse.json(environment)),
  http.get('/api/v1/admin/versions', () => pageOf(adminVersions)),
  http.get('/api/v1/admin/cost-centers', () => pageOf([adminCostCenter])),
  http.get('/api/v1/admin/config-keys', () => pageOf(adminConfigKeys)),
  http.get('/api/v1/admin/users', () => pageOf(users)),
  http.get('/api/v1/admin/audit', () => pageOf([auditEntry])),
  http.get('/api/v1/admin/gitops/status', () => HttpResponse.json(gitOpsStatus)),
  http.get('/api/v1/admin/dragonfly-license', () => HttpResponse.json(license)),
];
