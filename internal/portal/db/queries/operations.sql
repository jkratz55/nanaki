-- An operation is open until its status is succeeded, failed or timed_out (SPEC §6.11).
-- All queries that change a status return the same columns, with the status before.

-- name: InsertOperation :one
-- Returns no row if another operation is changing the instance.
INSERT INTO operations (id, instance_id, cluster_id, kind, params, status, requested_by, deadline)
VALUES (@id, @instance_id, @cluster_id, @kind, @params, 'queued', @requested_by,
  now() + make_interval(secs => @seconds::double precision))
ON CONFLICT (instance_id) WHERE status IN ('queued', 'dispatched', 'running') AND kind IN ('restart', 'flush', 'rotate_credentials')
DO NOTHING RETURNING *;

-- name: CountOpenDiagnostics :one
SELECT count(*) FROM operations
WHERE instance_id = @instance_id AND kind = 'diagnostic' AND status IN ('queued', 'dispatched', 'running');

-- name: ClaimOperations :many
-- Marks the oldest operations that wait for a cluster as sent through a connection of its
-- Agent. Returns none if there is a newer connection. Another process of the Agent must
-- not get what may have begun already.
WITH connection AS (
  SELECT c.id, c.session_id, c.connected_replica FROM clusters c
  WHERE c.id = @cluster_id AND c.connection_id = @connection_id::uuid FOR SHARE
), waiting AS (
  SELECT o.id, o.status FROM operations o JOIN connection ON connection.id = o.cluster_id
  WHERE o.status = 'queued' AND o.deadline > now()
    AND (o.agent_session_id IS NULL OR o.agent_session_id = connection.session_id OR o.kind = 'diagnostic')
  ORDER BY o.created_at, o.id
  LIMIT sqlc.arg(max_rows) FOR UPDATE OF o SKIP LOCKED
)
UPDATE operations SET status = 'dispatched', dispatched_by = connection.connected_replica,
  agent_session_id = connection.session_id, dispatched_at = now()
FROM waiting, connection, instances
WHERE operations.id = waiting.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), waiting.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id, instances.resource_kind, instances.observed_uid;

-- name: ReturnOperations :many
-- Makes operations wait again that were not sent after all.
UPDATE operations SET status = 'queued', dispatched_by = NULL, agent_session_id = NULL, dispatched_at = NULL
FROM (SELECT o.id, o.status FROM operations o WHERE o.id = ANY(@ids::uuid[]) AND o.status = 'dispatched' FOR UPDATE) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: StartOperation :many
-- The Agent has received it. It may be waiting again because that took so long.
UPDATE operations SET status = 'running', started_at = now()
FROM (SELECT o.id, o.status FROM operations o
  WHERE o.id = @id AND o.cluster_id = @cluster_id AND o.status IN ('queued', 'dispatched') FOR UPDATE) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: AddOperationProgress :many
-- Keeps the newest 50 messages.
UPDATE operations SET progress = (
  SELECT jsonb_agg(newest.entry ORDER BY newest.position) FROM (
    SELECT entries.entry, entries.position
    FROM jsonb_array_elements(operations.progress || sqlc.arg(entry)::jsonb) WITH ORDINALITY AS entries(entry, position)
    ORDER BY entries.position DESC LIMIT 50) AS newest)
FROM (SELECT o.id, o.status FROM operations o
  WHERE o.id = @id AND o.cluster_id = @cluster_id AND o.status IN ('queued', 'dispatched', 'running') FOR UPDATE) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: FinishOperation :many
-- Only the credentials that somebody has asked to see are sealed.
UPDATE operations SET status = @status, error_code = @error_code, error_message = @error_message, result = @result, finished_at = now(),
  sealed_result = CASE WHEN operations.kind = 'reveal_credentials' THEN sqlc.narg(sealed_result)::bytea END
FROM (SELECT o.id, o.status FROM operations o
  WHERE o.id = @id AND o.cluster_id = @cluster_id AND o.status IN ('queued', 'dispatched', 'running') FOR UPDATE) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: FailOperationsOfOtherSessions :many
-- Ends what another process of the Agent may have begun. Diagnostics can simply be
-- repeated.
UPDATE operations SET
  status = CASE WHEN operations.kind = 'diagnostic' THEN 'queued' ELSE 'failed' END,
  error_code = CASE WHEN operations.kind = 'diagnostic' THEN NULL ELSE 'agent_restarted' END,
  error_message = CASE WHEN operations.kind = 'diagnostic' THEN NULL ELSE @message::text END,
  finished_at = CASE WHEN operations.kind = 'diagnostic' THEN NULL ELSE now() END,
  started_at = CASE WHEN operations.kind = 'diagnostic' THEN NULL ELSE operations.started_at END
FROM (SELECT o.id, o.status FROM operations o
  WHERE o.cluster_id = @cluster_id AND o.agent_session_id <> @session_id::text
    AND (o.status IN ('dispatched', 'running') OR o.status = 'queued' AND o.kind <> 'diagnostic')
  ORDER BY o.id FOR UPDATE) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: RequeueLostOperations :many
-- Makes operations wait again that the Agent has not acknowledged in time, or that were
-- sent by a replica to which the Agent is no longer connected.
UPDATE operations SET status = 'queued'
FROM (SELECT o.id, o.status FROM operations o JOIN clusters ON clusters.id = o.cluster_id
  WHERE o.status = 'dispatched' AND (o.dispatched_at < now() - make_interval(secs => @ack_seconds::double precision)
    OR o.dispatched_by IS DISTINCT FROM clusters.connected_replica)
  ORDER BY o.id FOR UPDATE OF o) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: TimeOutOperations :many
-- The Agent, which knows how far it has come, has 10 seconds to say so itself.
UPDATE operations SET status = 'timed_out', error_message = @message::text, finished_at = now()
FROM (SELECT o.id, o.status FROM operations o
  WHERE o.status IN ('queued', 'dispatched', 'running')
    AND o.deadline < now() - CASE WHEN o.status = 'running' THEN interval '10 seconds' ELSE interval '0' END
  ORDER BY o.id FOR UPDATE) AS before, instances
WHERE operations.id = before.id AND instances.id = operations.instance_id
RETURNING sqlc.embed(operations), before.status AS status_before, instances.namespace AS instance_namespace,
  instances.name AS instance_name, instances.team_id;

-- name: TakeSealedResult :one
-- Returns what the Agent has sealed, which nobody can take a second time.
UPDATE operations SET sealed_result = NULL
FROM (SELECT o.id, o.sealed_result FROM operations o WHERE o.id = @id FOR UPDATE) AS before
WHERE operations.id = before.id
RETURNING before.sealed_result;

-- name: ScrubSealedResults :execrows
-- Whoever has asked for these does not wait any more.
UPDATE operations SET sealed_result = NULL
WHERE sealed_result IS NOT NULL AND finished_at < now() - interval '60 seconds';

-- Reading ------------------------------------------------------------------

-- name: GetOperation :one
SELECT sqlc.embed(operations), users.email AS requester_email, users.display_name AS requester_name
FROM operations LEFT JOIN users ON users.id = operations.requested_by
WHERE operations.id = @id;

-- name: ListOperations :many
-- Without the results, each of which can have several megabytes.
SELECT operations.id, operations.instance_id, operations.kind, operations.params, operations.status, operations.error_code,
  operations.error_message, operations.progress, operations.requested_by, operations.deadline, operations.created_at,
  operations.started_at, operations.finished_at, users.email AS requester_email, users.display_name AS requester_name
FROM operations LEFT JOIN users ON users.id = operations.requested_by
WHERE operations.instance_id = @instance_id
  AND (sqlc.narg(kind)::text IS NULL OR operations.kind = sqlc.narg(kind))
  AND (sqlc.narg(status)::text IS NULL OR operations.status = sqlc.narg(status))
ORDER BY operations.created_at DESC, operations.id DESC
LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: CountOperations :one
-- The filters are those of ListOperations.
SELECT count(*) FROM operations
WHERE instance_id = @instance_id
  AND (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind))
  AND (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status));
