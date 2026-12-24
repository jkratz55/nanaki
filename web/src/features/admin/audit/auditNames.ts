import type { AuditOutcome } from '@/api/generated';
import { statuses } from '@/components/statuses';
import { toWords } from '@/lib/format';

/** What entries can be about, as the Portal calls it (SPEC §13.14). */
const targetTypes = [
  'instance',
  'operation',
  'change_request',
  'team',
  'user',
  'cluster',
  'environment',
  'version',
  'cost_center',
  'config_key',
  'fleet_repository',
  'indexer_warning',
];

/** What can be filtered by. */
export const targetChoices = targetTypes.map((type) => ({ value: type, label: toTitle(type) }));

/** The outcomes that can be filtered by. */
export const outcomeChoices = (['success', 'denied', 'error'] satisfies AuditOutcome[]).map(
  (outcome) => ({ value: outcome, label: statuses[outcome].label }),
);

/**
 * The actions that can be suggested. There may be others: the Portal does not check what is
 * searched for.
 */
export const actionSuggestions = [
  'login',
  'credentials.reveal',
  'instance.create',
  'instance.update',
  'instance.delete',
  'instance.assign_team',
  'operation.restart',
  'operation.flush',
  'operation.rotate_credentials',
  'operation.diagnostic',
  'operation.succeeded',
  'operation.failed',
  'operation.timed_out',
  'change.approve',
  'change.reject',
  'change.cancel',
  'change.retry',
  'change_request.pr_opened',
  'change_request.awaiting_approval',
  'change_request.merged',
  'change_request.applied',
  'change_request.declined',
  'change_request.failed',
  'change_request.superseded',
  'change_request.found_in_git',
  'team.create',
  'team.update',
  'team.add_member',
  'team.change_role',
  'team.remove_member',
  'user.update',
  'cluster.create',
  'cluster.update',
  'cluster.delete',
  'cluster.session_replaced',
  'cluster_token.create',
  'cluster_token.revoke',
  'environment.create',
  'environment.update',
  'version.create',
  'version.update',
  'cost_center.create',
  'cost_center.update',
  'config_key.create',
  'config_key.update',
  'fleet.reindex',
  'fleet.resolve_warning',
];

/** Writes a name of the Portal for people, such as "Change request" for "change_request". */
export function toTitle(name: string): string {
  return toWords(name.replaceAll('_', ' '));
}
