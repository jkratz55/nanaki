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

const comingSoon = page(() => import('./ComingSoonPage'));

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
              { path: 'teams', ...comingSoon },
              { path: 'teams/:id', ...comingSoon },
              {
                path: 'admin',
                Component: RequireAdmin,
                children: [
                  { path: 'clusters', ...comingSoon },
                  { path: 'clusters/:id', ...comingSoon },
                  { path: 'environments', ...comingSoon },
                  { path: 'environments/:id', ...comingSoon },
                  { path: 'versions', ...comingSoon },
                  { path: 'cost-centers', ...comingSoon },
                  { path: 'config-keys', ...comingSoon },
                  { path: 'users', ...comingSoon },
                  { path: 'audit', ...comingSoon },
                  { path: 'fleet-repo', ...comingSoon },
                  { path: 'license', ...comingSoon },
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
