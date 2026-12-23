import type { ChangeRequestStatus, ListChangeRequestsData } from '@/api/generated';
import type { TableView } from '@/components/DataTable';
import { firstPage, parseId, parsePaging } from '@/lib/addressParams';

/** What the list shows. It is kept in the address, so that it can be shared and bookmarked. */
export interface ChangesView extends TableView {
  statuses: readonly ChangeRequestStatus[];
  environmentId: string | null;
  teamId: string | null;
  isMine: boolean;
  /** Only what the user could approve now. */
  needsApproval: boolean;
}

/** All statuses, in the order in which a change goes through them. */
export const changeStatuses: readonly ChangeRequestStatus[] = [
  'pending',
  'pr_open',
  'awaiting_approval',
  'merged',
  'applied',
  'declined',
  'cancelled',
  'failed',
  'superseded',
];

const latestFirst = '-createdAt';
const oldestFirst = 'createdAt';

/**
 * Reads the view from the address. What makes no sense there is ignored.
 *
 * @param hasApprovals Whether something is waiting for the user's approval. That is shown if the
 *   address says nothing at all.
 */
export function parseChangesView(params: URLSearchParams, hasApprovals: boolean): ChangesView {
  return {
    statuses: changeStatuses.filter((status) => params.getAll('status').includes(status)),
    environmentId: parseId(params.get('environment')),
    teamId: parseId(params.get('team')),
    isMine: params.get('mine') === 'only',
    needsApproval: params.size === 0 ? hasApprovals : params.get('approval') === 'needed',
    ...parsePaging(params),
    sort: params.get('sort') === oldestFirst ? oldestFirst : latestFirst,
  };
}

/** Writes the view for the address, leaving out most of what is as usual. */
export function formatChangesView(view: ChangesView): URLSearchParams {
  const params = new URLSearchParams(view.statuses.map((status) => ['status', status]));
  const set = (name: string, value: string | number | null, usual?: number) => {
    if (value !== null && value !== usual) {
      params.set(name, String(value));
    }
  };
  set('environment', view.environmentId);
  set('team', view.teamId);
  set('mine', view.isMine ? 'only' : null);
  set('approval', view.needsApproval ? 'needed' : null);
  set('sort', view.sort === oldestFirst ? oldestFirst : null);
  set('page', view.page, firstPage.page);
  set('pageSize', view.pageSize, firstPage.pageSize);
  if (params.size === 0) {
    // Not the same as an empty address, which may show only what needs approval.
    params.set('approval', 'any');
  }
  return params;
}

/** Shows all changes. */
export const noFilters = {
  statuses: [],
  environmentId: null,
  teamId: null,
  isMine: false,
  needsApproval: false,
} satisfies Partial<ChangesView>;

/** Whether changes may be missing in the list because the user is looking for some only. */
export function isFiltered(view: ChangesView): boolean {
  return (
    view.statuses.length > 0 ||
    view.environmentId !== null ||
    view.teamId !== null ||
    view.isMine ||
    view.needsApproval
  );
}

/** Translates the view into a query of the API. */
export function toChangesQuery(view: ChangesView): NonNullable<ListChangeRequestsData['query']> {
  return {
    page: view.page,
    pageSize: view.pageSize,
    sort: view.sort === oldestFirst ? oldestFirst : latestFirst,
    ...(view.statuses.length > 0 && { status: [...view.statuses] }),
    ...(view.environmentId !== null && { environmentId: view.environmentId }),
    ...(view.teamId !== null && { teamId: view.teamId }),
    ...(view.isMine && { requestedByMe: true }),
    ...(view.needsApproval && { needsApproval: true }),
  };
}
