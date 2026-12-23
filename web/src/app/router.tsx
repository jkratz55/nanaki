import type { ComponentType } from 'react';
import { Navigate, type RouteObject } from 'react-router';
import { LoadingPage } from '@/components/LoadingPage';
import { SignedInApp } from './SignedInApp';
import NotFoundPage from './errors/NotFoundPage';
import RouteErrorPage from './errors/RouteErrorPage';
import { RequireAdmin } from './session/RequireAdmin';

/** Loads a page when somebody goes there. */
function page(load: () => Promise<{ default: ComponentType }>): Pick<RouteObject, 'lazy'> {
  return { lazy: async () => ({ Component: (await load()).default }) };
}

/** All addresses of the application (SPEC §15.4). */
export const routes: RouteObject[] = [
  {
    ErrorBoundary: RouteErrorPage,
    HydrateFallback: LoadingPage,
    children: [
      { path: 'signed-out', ...page(() => import('./session/SignedOutPage')) },
      {
        Component: SignedInApp,
        children: [
          {
            // Within the frame, so that the navigation stays if a page fails.
            ErrorBoundary: RouteErrorPage,
            children: [
              { index: true, element: <Navigate to="/instances" replace /> },
              {
                path: 'instances',
                ...page(() => import('@/features/instances/list/InstancesPage')),
              },
              {
                path: 'instances/new',
                ...page(() => import('@/features/instances/provision/ProvisionPage')),
              },
              {
                path: 'instances/:id',
                ...page(() => import('@/features/instances/detail/InstanceDetailPage')),
              },
              {
                path: 'changes',
                ...page(() => import('@/features/changes/ChangeRequestsPage')),
              },
              {
                path: 'changes/:id',
                ...page(() => import('@/features/changes/ChangeRequestPage')),
              },
              { path: 'teams', ...page(() => import('@/features/teams/TeamsPage')) },
              { path: 'teams/:id', ...page(() => import('@/features/teams/TeamPage')) },
              {
                path: 'admin',
                Component: RequireAdmin,
                children: [
                  {
                    path: 'clusters',
                    ...page(() => import('@/features/admin/clusters/ClustersPage')),
                  },
                  {
                    path: 'clusters/:id',
                    ...page(() => import('@/features/admin/clusters/ClusterPage')),
                  },
                  {
                    path: 'environments',
                    ...page(() => import('@/features/admin/environments/EnvironmentsPage')),
                  },
                  {
                    path: 'environments/new',
                    ...page(() => import('@/features/admin/environments/NewEnvironmentPage')),
                  },
                  {
                    path: 'environments/:id',
                    ...page(() => import('@/features/admin/environments/EnvironmentPage')),
                  },
                  {
                    path: 'versions',
                    ...page(() => import('@/features/admin/versions/VersionsPage')),
                  },
                  {
                    path: 'cost-centers',
                    ...page(() => import('@/features/admin/costCenters/CostCentersPage')),
                  },
                  {
                    path: 'config-keys',
                    ...page(() => import('@/features/admin/configKeys/ConfigKeysPage')),
                  },
                  { path: 'users', ...page(() => import('@/features/admin/users/UsersPage')) },
                  { path: 'audit', ...page(() => import('@/features/admin/audit/AuditPage')) },
                  {
                    path: 'fleet-repo',
                    ...page(() => import('@/features/admin/fleetRepo/FleetRepoPage')),
                  },
                  {
                    path: 'license',
                    ...page(() => import('@/features/admin/license/LicensePage')),
                  },
                ],
              },
              { path: '*', Component: NotFoundPage },
            ],
          },
        ],
      },
    ],
  },
];
