-- name: InsertAuditEntry :exec
INSERT INTO audit_log (id, actor_id, actor_email, action, target_type, target_id, target_name,
                       instance_id, team_id, cluster_id, outcome, details, request_id, source_ip, user_agent)
VALUES (@id, @actor_id, @actor_email, @action, @target_type, @target_id, @target_name,
        @instance_id, @team_id, @cluster_id, @outcome, @details, @request_id, @source_ip, @user_agent);

-- name: FinishAuditEntry :execrows
-- Sets the outcome of an entry that was written before it was known.
UPDATE audit_log SET outcome = @outcome, details = details - 'pending'
WHERE id = @id AND details ? 'pending';

-- name: ListAuditEntries :many
SELECT * FROM audit_log
WHERE position(lower(@actor::text) IN lower(actor_email)) > 0
  AND (sqlc.narg(action)::text IS NULL OR action = sqlc.narg(action))
  AND (sqlc.narg(target_type)::text IS NULL OR target_type = sqlc.narg(target_type))
  AND (sqlc.narg(instance_id)::uuid IS NULL OR instance_id = sqlc.narg(instance_id))
  AND (sqlc.narg(team_id)::uuid IS NULL OR team_id = sqlc.narg(team_id))
  AND (sqlc.narg(outcome)::text IS NULL OR outcome = sqlc.narg(outcome))
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR at >= sqlc.narg(from_time))
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR at < sqlc.narg(to_time))
ORDER BY at DESC, id DESC LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: CountAuditEntries :one
-- The filters are those of ListAuditEntries.
SELECT count(*) FROM audit_log
WHERE position(lower(@actor::text) IN lower(actor_email)) > 0
  AND (sqlc.narg(action)::text IS NULL OR action = sqlc.narg(action))
  AND (sqlc.narg(target_type)::text IS NULL OR target_type = sqlc.narg(target_type))
  AND (sqlc.narg(instance_id)::uuid IS NULL OR instance_id = sqlc.narg(instance_id))
  AND (sqlc.narg(team_id)::uuid IS NULL OR team_id = sqlc.narg(team_id))
  AND (sqlc.narg(outcome)::text IS NULL OR outcome = sqlc.narg(outcome))
  AND (sqlc.narg(from_time)::timestamptz IS NULL OR at >= sqlc.narg(from_time))
  AND (sqlc.narg(to_time)::timestamptz IS NULL OR at < sqlc.narg(to_time));

-- name: ListInstanceActivity :many
-- Everything that happened to an instance, once (SPEC §14.4). Change requests and operations
-- are there as they are now, so of the audit log only what is neither counts. That somebody
-- has looked at the password is an operation too, but the log knows how it ended for them.
SELECT entries.type::text AS type, entries.id::uuid AS id, entries.at::timestamptz AS at, entries.action::text AS action,
  entries.status::text AS status, entries.details::jsonb AS details, entries.is_from_git::boolean AS is_from_git,
  coalesce(users.email::text, entries.actor_email)::text AS actor_email, coalesce(users.display_name, '')::text AS actor_name
FROM (
  SELECT 'change_request' AS type, c.id, c.created_at AS at, c.requested_by AS actor_id, '' AS actor_email,
    c.type AS action, c.status, '{}'::jsonb AS details, c.source = 'git' AS is_from_git
  FROM change_requests c WHERE c.instance_id = @instance_id
  UNION ALL
  SELECT 'operation', o.id, o.created_at, o.requested_by, '', o.kind, o.status, o.params, false
  FROM operations o WHERE o.instance_id = @instance_id AND o.kind <> 'reveal_credentials'
  UNION ALL
  SELECT 'audit', a.id, a.at, a.actor_id, a.actor_email, a.action, a.outcome, a.details, false
  FROM audit_log a
  WHERE a.instance_id = @instance_id AND a.action IN ('credentials.reveal', 'instance.assign_team') AND a.outcome <> 'denied'
) AS entries LEFT JOIN users ON users.id = entries.actor_id
ORDER BY entries.at DESC, entries.id DESC LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: CountInstanceActivity :one
-- Counts what ListInstanceActivity lists.
SELECT (
  (SELECT count(*) FROM change_requests c WHERE c.instance_id = @instance_id)
  + (SELECT count(*) FROM operations o WHERE o.instance_id = @instance_id AND o.kind <> 'reveal_credentials')
  + (SELECT count(*) FROM audit_log a
     WHERE a.instance_id = @instance_id AND a.action IN ('credentials.reveal', 'instance.assign_team') AND a.outcome <> 'denied')
)::bigint;
