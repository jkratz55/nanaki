import type { Engine, InstanceStatus, ListInstancesData } from '@/api/generated';
import type { TableView } from '@/components/DataTable';

type Query = NonNullable<ListInstancesData['query']>;
type Sort = NonNullable<Query['sort']>;

/** What the list shows. It is kept in the address, so that it can be shared and bookmarked. */
export interface ListView extends TableView {
  /** Part of the name. */
  q: string;
  engine: Engine | null;
  environmentId: string | null;
  teamId: string | null;
  statuses: readonly InstanceStatus[];
  showsUnmanaged: boolean;
  /** Also instances whose creation was rejected. */
  showsDeleted: boolean;
}

/** What the list shows if the address says nothing else. */
export const defaultView: ListView = {
  q: '',
  engine: null,
  environmentId: null,
  teamId: null,
  statuses: [],
  showsUnmanaged: true,
  showsDeleted: false,
  page: 1,
  pageSize: 25,
  sort: 'name',
};

const engines: readonly Engine[] = ['redis', 'dragonfly'];
const liveStatuses: readonly InstanceStatus[] = [
  'requested',
  'provisioning',
  'ready',
  'updating',
  'degraded',
  'missing',
  'failed',
  'deleting',
];
const deletedStatuses: readonly InstanceStatus[] = ['deleted', 'rejected'];
const sortFields = ['name', 'createdAt', 'status', 'memoryMb', 'version'] as const;
const sorts: readonly Sort[] = sortFields.flatMap((field) => [field, `-${field}` as const]);
const pageSizes = [25, 50, 100];
const uuid = /^[\da-f]{8}(-[\da-f]{4}){3}-[\da-f]{12}$/i;
const maxTextLength = 100;

/** Returns the statuses that an instance in the list can have. */
export function possibleStatuses(showsDeleted: boolean): readonly InstanceStatus[] {
  return showsDeleted ? [...liveStatuses, ...deletedStatuses] : liveStatuses;
}

/** Reads the view from the address. What makes no sense there is ignored. */
export function parseView(params: URLSearchParams): ListView {
  const showsDeleted = params.get('deleted') === 'show';
  const page = Number(params.get('page'));
  const pageSize = Number(params.get('pageSize'));
  return {
    q: (params.get('q') ?? '').slice(0, maxTextLength),
    engine: engines.find((engine) => engine === params.get('engine')) ?? null,
    environmentId: parseId(params.get('environment')),
    teamId: parseId(params.get('team')),
    statuses: possibleStatuses(showsDeleted).filter((status) =>
      params.getAll('status').includes(status),
    ),
    showsUnmanaged: params.get('unmanaged') !== 'hide',
    showsDeleted,
    page: Number.isSafeInteger(page) && page > 0 && page < 1_000_000 ? page : defaultView.page,
    pageSize: pageSizes.includes(pageSize) ? pageSize : defaultView.pageSize,
    sort: sorts.find((sort) => sort === params.get('sort')) ?? defaultView.sort,
  };
}

function parseId(value: string | null): string | null {
  return value !== null && uuid.test(value) ? value : null;
}

/** Writes the view for the address, leaving out what is as usual. */
export function formatView(view: ListView): URLSearchParams {
  const params = new URLSearchParams();
  const set = (name: string, value: string | number | null | undefined, usual: unknown) => {
    if (value !== null && value !== undefined && value !== usual) {
      params.set(name, String(value));
    }
  };
  set('q', view.q, defaultView.q);
  set('engine', view.engine, defaultView.engine);
  set('environment', view.environmentId, defaultView.environmentId);
  set('team', view.teamId, defaultView.teamId);
  for (const status of view.statuses) {
    params.append('status', status);
  }
  set('unmanaged', view.showsUnmanaged ? null : 'hide', null);
  set('deleted', view.showsDeleted ? 'show' : null, null);
  set('sort', view.sort, defaultView.sort);
  set('page', view.page, defaultView.page);
  set('pageSize', view.pageSize, defaultView.pageSize);
  return params;
}

/** Whether instances may be missing in the list because the user is looking for some only. */
export function isFiltered(view: ListView): boolean {
  return (
    view.q.trim() !== '' ||
    view.engine !== null ||
    view.environmentId !== null ||
    view.teamId !== null ||
    view.statuses.length > 0 ||
    !view.showsUnmanaged
  );
}

/** Translates the view into a query of the API. */
export function toQuery(view: ListView): Query {
  const q = view.q.trim();
  const sort = sorts.find((each) => each === view.sort);
  return {
    page: view.page,
    pageSize: view.pageSize,
    ...(sort !== undefined && { sort }),
    ...(q !== '' && { q }),
    ...(view.engine !== null && { engine: view.engine }),
    ...(view.environmentId !== null && { environmentId: view.environmentId }),
    ...(view.teamId !== null && { teamId: view.teamId }),
    ...(view.statuses.length > 0 && { status: [...view.statuses] }),
    ...(!view.showsUnmanaged && { managed: true }),
    ...(view.showsDeleted && { includeDeleted: true }),
  };
}
