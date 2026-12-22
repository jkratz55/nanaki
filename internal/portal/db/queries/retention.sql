-- name: DeleteFinishedOperations :execrows
DELETE FROM operations
WHERE status IN ('succeeded', 'failed', 'timed_out') AND coalesce(finished_at, created_at) < @before::timestamptz;

-- name: DeleteOldInstances :execrows
-- Their operations and change requests go with them (ON DELETE CASCADE).
DELETE FROM instances
WHERE status IN ('deleted', 'rejected') AND coalesce(deleted_at, updated_at) < @before::timestamptz;

-- name: DeleteAuditEntries :execrows
DELETE FROM audit_log WHERE at < @before::timestamptz;
