import type {
  AuditOutcome,
  ChangeRequestStatus,
  InstanceStatus,
  OperationStatus,
  VersionStatus,
} from '@/api/generated';

/** Whether something that administrators manage can be used. */
type Availability = VersionStatus | 'inactive' | 'revoked';

/** Whether there is an Agent of a cluster. */
type Connection = 'connected' | 'disconnected' | 'never_connected';

/** The status of anything. */
export type Status =
  InstanceStatus | ChangeRequestStatus | OperationStatus | Availability | Connection | AuditOutcome;

/** What a status means for the user. It decides about the colour and the icon. */
export type StatusTone = 'success' | 'progress' | 'warning' | 'error' | 'inactive';

/** The only place that says how statuses look (SPEC §15.3). */
export const statuses: Record<Status, { label: string; tone: StatusTone }> = {
  // Instances
  requested: { label: 'Requested', tone: 'progress' },
  provisioning: { label: 'Provisioning', tone: 'progress' },
  ready: { label: 'Ready', tone: 'success' },
  updating: { label: 'Updating', tone: 'progress' },
  degraded: { label: 'Degraded', tone: 'warning' },
  failed: { label: 'Failed', tone: 'error' }, // also of changes and operations
  deleting: { label: 'Deleting', tone: 'progress' },
  deleted: { label: 'Deleted', tone: 'inactive' },
  missing: { label: 'Missing', tone: 'warning' },
  rejected: { label: 'Rejected', tone: 'error' },
  // Change requests
  pending: { label: 'Pending', tone: 'progress' },
  pr_open: { label: 'Pull request open', tone: 'progress' },
  awaiting_approval: { label: 'Awaiting approval', tone: 'warning' },
  merged: { label: 'Being applied', tone: 'progress' },
  applied: { label: 'Applied', tone: 'success' },
  declined: { label: 'Declined', tone: 'error' },
  cancelled: { label: 'Cancelled', tone: 'inactive' },
  superseded: { label: 'Superseded', tone: 'inactive' },
  // Operations
  queued: { label: 'Queued', tone: 'progress' },
  dispatched: { label: 'Starting', tone: 'progress' },
  running: { label: 'Running', tone: 'progress' },
  succeeded: { label: 'Succeeded', tone: 'success' },
  timed_out: { label: 'Timed out', tone: 'error' },
  // Versions, settings, teams and so on
  active: { label: 'Active', tone: 'success' },
  deprecated: { label: 'Deprecated', tone: 'warning' },
  disabled: { label: 'Disabled', tone: 'inactive' },
  inactive: { label: 'Inactive', tone: 'inactive' },
  revoked: { label: 'Revoked', tone: 'inactive' },
  // Clusters
  connected: { label: 'Connected', tone: 'success' },
  disconnected: { label: 'Disconnected', tone: 'error' },
  never_connected: { label: 'Never connected', tone: 'inactive' },
  // Audit log
  success: { label: 'Success', tone: 'success' },
  denied: { label: 'Denied', tone: 'warning' },
  error: { label: 'Error', tone: 'error' },
};
