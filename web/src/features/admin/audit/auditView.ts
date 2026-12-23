import type { AuditOutcome, ListAuditEntriesData } from '@/api/generated';
import { parseId, parsePaging } from '@/lib/addressParams';
import { outcomeChoices } from './auditNames';

const dayMs = 24 * 60 * 60 * 1000;
const maxTextLength = 100;
const firstYear = 2000;

/** What the log shows. It is kept in the address, so that it can be shared and bookmarked. */
export interface AuditView {
  page: number;
  pageSize: number;
  /** Part of an e-mail address. */
  actor: string;
  action: string;
  targetType: string;
  outcome: AuditOutcome | null;
  teamId: string | null;
  instanceId: string | null;
  /** The first day, such as "2026-07-30". */
  from: string;
  /** The last day. */
  until: string;
}

/** Reads the view from the address. What makes no sense there is ignored. */
export function parseAuditView(params: URLSearchParams): AuditView {
  const text = (name: string) => (params.get(name) ?? '').slice(0, maxTextLength);
  const day = (name: string) => (isDay(text(name)) ? text(name) : '');
  return {
    ...parsePaging(params),
    actor: text('actor'),
    action: text('action'),
    targetType: text('about'),
    outcome: outcomeChoices.find(({ value }) => value === params.get('outcome'))?.value ?? null,
    teamId: parseId(params.get('team')),
    instanceId: parseId(params.get('instance')),
    from: day('from'),
    until: day('until'),
  };
}

/** Whether a text is a day. While somebody types a year, it is in ancient times. */
export function isDay(text: string): boolean {
  const time = Date.parse(`${text}T00:00:00Z`);
  return !Number.isNaN(time) && new Date(time).getUTCFullYear() >= firstYear;
}

/** Whether entries may be missing because the user is looking for some only. */
export function isFiltered(view: AuditView): boolean {
  const { actor, action, targetType, outcome, teamId, instanceId, from, until } = view;
  const filters = [actor, action, targetType, outcome, teamId, instanceId, from, until];
  return filters.some((value) => value !== null && value !== '');
}

/** Translates the view into a query of the API. Days are those of UTC. */
export function toAuditQuery(view: AuditView): NonNullable<ListAuditEntriesData['query']> {
  const { page, pageSize, outcome, teamId, instanceId, from, until } = view;
  return {
    page,
    pageSize,
    ...(view.actor !== '' && { actor: view.actor }),
    ...(view.action !== '' && { action: view.action }),
    ...(view.targetType !== '' && { targetType: view.targetType }),
    ...(outcome !== null && { outcome }),
    ...(teamId !== null && { teamId }),
    ...(instanceId !== null && { instanceId }),
    ...(from !== '' && { from: new Date(from).toISOString() }),
    // The API wants the first moment that no longer counts.
    ...(until !== '' && { to: new Date(Date.parse(until) + dayMs).toISOString() }),
  };
}
