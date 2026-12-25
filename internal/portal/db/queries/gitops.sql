-- name: RecordWebhook :exec
INSERT INTO git_state (id, last_webhook_at) VALUES (true, now())
ON CONFLICT (id) DO UPDATE SET last_webhook_at = excluded.last_webhook_at;

-- name: HastenChangeRequest :execrows
-- Lets the GitOps worker look at the change request of a pull request at once.
UPDATE change_requests SET next_attempt_at = now()
WHERE pr_id = @pr_id::bigint AND status IN ('pending', 'pr_open', 'awaiting_approval', 'merged');

-- name: HastenMergedChanges :execrows
-- Lets the GitOps worker find out at once whether changes of an instance have arrived.
UPDATE change_requests SET next_attempt_at = now() WHERE instance_id = @instance_id AND status = 'merged';

-- name: HastenCreation :exec
-- Lets the GitOps worker look at once at the request that is to create an instance.
UPDATE change_requests SET next_attempt_at = now()
WHERE instance_id = @instance_id AND type = 'create' AND status IN ('pending', 'pr_open', 'awaiting_approval');

-- The GitOps worker --------------------------------------------------------

-- name: ClaimChangeRequest :one
-- Takes the change request that has waited for longest, but those first that somebody wants
-- to be withdrawn. While it is claimed, next_attempt_at is far away. Whoever brings it
-- forward in the meantime is thus not overlooked when it is released.
UPDATE change_requests SET locked_by = @locked_by::text, locked_until = now() + make_interval(secs => @lease_seconds::float8),
  next_attempt_at = now() + interval '1 day'
WHERE id = (
  SELECT id FROM change_requests
  WHERE status IN ('pending', 'pr_open', 'awaiting_approval', 'merged')
    AND ((locked_until IS NULL AND next_attempt_at <= now()) OR locked_until < now())
  ORDER BY (requested_action IS NULL), next_attempt_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
) RETURNING *;

-- name: SaveChangeRequest :one
-- Also notes when the change request entered its status, by the clock of the database.
-- merged_at is the time of this statement and not that of the start of the transaction, which
-- may have waited for the indexer: that has to notice what was merged after it had looked.
-- Returns no row if the change request is not as the worker knows it. What the API writes
-- (approved_by, approved_at, requested_action, decided_by) is not touched, except that a
-- request to withdraw is void once it is too late.
UPDATE change_requests SET status = @status::text, render_inputs = @render_inputs, branch = @branch, base_commit = @base_commit,
  commit_sha = @commit_sha, merge_commit = @merge_commit, pr_id = @pr_id, pr_url = @pr_url, pr_version = @pr_version,
  merge_blocked_reason = @merge_blocked_reason, conflicts = @conflicts, error = @error,
  approval_source = CASE WHEN approved_at IS NULL THEN @approval_source ELSE approval_source END,
  bitbucket_approver = CASE WHEN approved_at IS NULL THEN @bitbucket_approver ELSE bitbucket_approver END,
  requested_action = CASE WHEN @status::text IN ('pending', 'pr_open', 'awaiting_approval') THEN requested_action END,
  merged_at = CASE WHEN @status::text = 'merged' THEN clock_timestamp() ELSE merged_at END,
  applied_at = CASE WHEN @status::text = 'applied' THEN now() ELSE applied_at END,
  closed_at = CASE WHEN @status::text IN ('pending', 'pr_open', 'awaiting_approval', 'merged') THEN closed_at ELSE now() END,
  updated_at = now()
WHERE id = @id AND status = @expected_status::text AND locked_by = @locked_by::text RETURNING *;

-- name: ReleaseChangeRequest :exec
-- The error of one that is closed says why, and stays.
UPDATE change_requests SET locked_by = NULL, locked_until = NULL, attempts = @attempts,
  next_attempt_at = LEAST(next_attempt_at, now() + make_interval(secs => @pause_seconds::float8)),
  error = CASE WHEN closed_at IS NULL THEN @error ELSE error END
WHERE id = @id AND locked_by = @locked_by::text;

-- name: MayStillMerge :one
-- Whether nobody else has the change request, or wants it to be withdrawn.
SELECT EXISTS (
  SELECT 1 FROM change_requests
  WHERE id = @id AND status = @status AND locked_by = @locked_by::text AND locked_until > now() AND requested_action IS NULL
);

-- name: IsMergedLater :one
-- Whether later is a change request of the same instance that was merged after id was, or
-- is the same one.
SELECT EXISTS (
  SELECT 1 FROM change_requests c JOIN change_requests l ON l.instance_id = c.instance_id
  WHERE c.id = @id AND l.id = @later AND l.merged_at >= c.merged_at
);

-- name: HasLaterApplied :one
-- Whether a change request of the same instance has arrived that was merged after this one.
SELECT EXISTS (
  SELECT 1 FROM change_requests c JOIN change_requests l ON l.instance_id = c.instance_id
  WHERE c.id = @id AND l.id <> c.id AND l.status = 'applied' AND l.merged_at >= c.merged_at
);

-- name: SupersedeMergedChanges :many
-- When an instance is gone, nothing can show any more that these have arrived.
UPDATE change_requests SET status = 'superseded', closed_at = now(), updated_at = now(), locked_by = NULL, locked_until = NULL
WHERE instance_id = @instance_id AND id <> @except_id AND status = 'merged' RETURNING *;

-- name: CountChangesInProgress :many
SELECT status, count(*) FROM change_requests
WHERE status IN ('pending', 'pr_open', 'awaiting_approval', 'merged') GROUP BY status;

-- name: RecordPush :exec
INSERT INTO git_state (id, last_successful_push_at) VALUES (true, now())
ON CONFLICT (id) DO UPDATE SET last_successful_push_at = excluded.last_successful_push_at;

-- name: RecordVeto :exec
INSERT INTO git_state (id, last_veto_reason, last_veto_at) VALUES (true, @reason, now())
ON CONFLICT (id) DO UPDATE SET last_veto_reason = excluded.last_veto_reason, last_veto_at = excluded.last_veto_at;

-- name: GetClusterName :one
SELECT name FROM clusters WHERE id = @id;

-- name: FindChangeStatus :one
SELECT status FROM change_requests WHERE id = @id;

-- name: ListUsersByEmail :many
SELECT * FROM users WHERE email = ANY(@emails::citext[]);

-- name: GetUserEmail :one
SELECT email FROM users WHERE id = @id;

-- Decisions ----------------------------------------------------------------
-- Each returns no row if it is too late.

-- name: ApproveChangeRequest :one
UPDATE change_requests SET approved_by = @approved_by::uuid, approved_at = now(), approval_source = 'portal',
  decision_comment = @comment, next_attempt_at = now(), updated_at = now()
WHERE id = @id AND status = 'awaiting_approval' AND approved_at IS NULL AND requested_action IS NULL RETURNING id;

-- name: RejectChangeRequest :one
UPDATE change_requests SET requested_action = 'reject', requested_action_at = now(), decided_by = @decided_by::uuid,
  decision_comment = @comment, next_attempt_at = now(), updated_at = now()
WHERE id = @id AND status = 'awaiting_approval' AND requested_action IS NULL RETURNING id;

-- name: CancelUntouchedChangeRequest :one
-- For one that the worker has not started with, so that there is nothing in Git yet.
UPDATE change_requests SET status = 'cancelled', decided_by = @decided_by::uuid, closed_at = now(), updated_at = now()
WHERE id = @id AND status = 'pending' AND branch IS NULL AND requested_action IS NULL
  AND (locked_until IS NULL OR locked_until < now()) RETURNING id;

-- name: CancelChangeRequest :one
UPDATE change_requests SET requested_action = 'cancel', requested_action_at = now(), decided_by = @decided_by::uuid,
  next_attempt_at = now(), updated_at = now()
WHERE id = @id AND status IN ('pending', 'pr_open', 'awaiting_approval') AND requested_action IS NULL RETURNING id;

-- Requests -----------------------------------------------------------------

-- name: InsertChangeRequest :one
-- Returns no row if the instance has a change request that waits to be merged.
INSERT INTO change_requests (id, instance_id, type, status, merge_policy, spec_before, spec_after, overwrite_manual_edits,
  reason, requested_by)
VALUES (@id, @instance_id, @type, 'pending', @merge_policy, @spec_before, @spec_after, @overwrite_manual_edits,
  @reason, @requested_by)
ON CONFLICT DO NOTHING RETURNING id;

-- name: HasOpenChange :one
SELECT EXISTS (
  SELECT 1 FROM change_requests WHERE instance_id = @instance_id AND status IN ('pending', 'pr_open', 'awaiting_approval')
);

-- The indexer --------------------------------------------------------------

-- name: BeginIndexing :one
-- The time is that of the database, by which merged_at is measured too.
SELECT clock_timestamp()::timestamptz AS started_at, git_state.indexed_commit, git_state.indexed_at
FROM (SELECT 1) one LEFT JOIN git_state ON true;

-- name: RecordFleetHead :exec
INSERT INTO git_state (id, head) VALUES (true, @head::text)
ON CONFLICT (id) DO UPDATE SET head = excluded.head;

-- name: FinishIndexing :exec
-- If somebody has asked for everything to be read again meanwhile, the commit stays empty.
INSERT INTO git_state (id, indexed_commit, indexed_at) VALUES (true, @commit::text, @started_at::timestamptz)
ON CONFLICT (id) DO UPDATE SET indexed_at = excluded.indexed_at, last_error = NULL,
  indexed_commit = CASE WHEN git_state.indexed_commit IS NOT DISTINCT FROM sqlc.narg(previous_commit)::text
    THEN excluded.indexed_commit ELSE git_state.indexed_commit END;

-- name: RecordIndexingError :exec
INSERT INTO git_state (id, last_error) VALUES (true, @error::text)
ON CONFLICT (id) DO UPDATE SET last_error = excluded.last_error;

-- name: ForgetIndexedCommit :exec
-- Makes the indexer read the whole repository again.
UPDATE git_state SET indexed_commit = NULL;

-- name: ListPathsMergedSince :many
-- The files of the instances whose change requests the worker has recorded as merged.
SELECT DISTINCT i.git_path::text FROM change_requests c JOIN instances i ON i.id = c.instance_id
WHERE c.source = 'portal' AND c.merged_at >= @since::timestamptz AND i.git_path IS NOT NULL;

-- name: HasMergedSince :one
SELECT EXISTS (
  SELECT 1 FROM change_requests WHERE instance_id = @instance_id AND source = 'portal' AND merged_at >= @since::timestamptz
);

-- name: ListFleetPaths :many
-- The files that should be there.
SELECT git_path::text FROM instances
WHERE managed AND git_present AND git_path IS NOT NULL AND status NOT IN ('deleted', 'rejected');

-- name: FindInstanceByPath :one
SELECT id FROM instances
WHERE managed AND git_present AND git_path = @git_path::text AND status NOT IN ('deleted', 'rejected') LIMIT 1;

-- name: FindPortalChange :one
SELECT * FROM change_requests WHERE id = @id AND instance_id = @instance_id AND source = 'portal';

-- name: HasOpenDeletion :one
SELECT EXISTS (
  SELECT 1 FROM change_requests
  WHERE instance_id = @instance_id AND type = 'delete' AND status IN ('pending', 'pr_open', 'awaiting_approval')
);

-- name: SupersedeMergedDeletions :many
-- For when the file of an instance is there again.
UPDATE change_requests SET status = 'superseded', closed_at = now(), updated_at = now(), locked_by = NULL, locked_until = NULL
WHERE instance_id = @instance_id AND type = 'delete' AND status = 'merged' RETURNING id;

-- name: InsertGitChange :exec
-- Records what somebody has changed in the fleet repository without the Portal.
INSERT INTO change_requests (id, instance_id, type, source, status, merge_policy, spec_before, spec_after, merge_commit, merged_at)
VALUES (@id, @instance_id, @type, 'git', 'merged', @merge_policy, @spec_before, @spec_after, @merge_commit::text, clock_timestamp());

-- name: ResolveOutdatedWarnings :exec
-- Resolves the warnings about a file, but not the one with this message.
UPDATE indexer_warnings SET resolved_at = now() WHERE path = @path AND resolved_at IS NULL AND message <> @message;

-- name: InsertIndexerWarning :execrows
-- Does nothing if there is an unresolved warning that says the same.
INSERT INTO indexer_warnings (id, path, commit, message)
SELECT @id::uuid, @path::text, @commit::text, @message::text
WHERE NOT EXISTS (
  SELECT 1 FROM indexer_warnings w WHERE w.path = @path::text AND w.message = @message::text AND w.resolved_at IS NULL
);

-- name: ListIndexerWarnings :many
SELECT * FROM indexer_warnings WHERE resolved_at IS NULL ORDER BY path, created_at, id;

-- name: ResolveIndexerWarning :one
-- Returns no row if there is no such warning.
UPDATE indexer_warnings SET resolved_at = COALESCE(resolved_at, now()) WHERE id = @id RETURNING *;

-- name: GetGitState :one
SELECT * FROM git_state;

-- Reading ------------------------------------------------------------------

-- name: GetChangeRequest :one
SELECT sqlc.embed(change_requests), sqlc.embed(instances),
  requester.email AS requester_email, requester.display_name AS requester_name, approver.email AS approver_email
FROM change_requests
  JOIN instances ON instances.id = change_requests.instance_id
  LEFT JOIN users requester ON requester.id = change_requests.requested_by
  LEFT JOIN users approver ON approver.id = change_requests.approved_by
WHERE change_requests.id = @id;

-- name: ListChangeRequests :many
-- Those that the filters match and the viewer may see. approvable selects those that wait
-- for a decision, and not_requested_by leaves out those that the viewer may not decide about.
SELECT sqlc.embed(change_requests), sqlc.embed(instances),
  requester.email AS requester_email, requester.display_name AS requester_name, approver.email AS approver_email
FROM change_requests
  JOIN instances ON instances.id = change_requests.instance_id
  LEFT JOIN users requester ON requester.id = change_requests.requested_by
  LEFT JOIN users approver ON approver.id = change_requests.approved_by
WHERE (@everything::boolean OR instances.team_id = ANY(@viewer_teams::uuid[]))
  AND (sqlc.narg(statuses)::text[] IS NULL OR change_requests.status = ANY(sqlc.narg(statuses)))
  AND (sqlc.narg(instance_id)::uuid IS NULL OR change_requests.instance_id = sqlc.narg(instance_id))
  AND (sqlc.narg(team_id)::uuid IS NULL OR instances.team_id = sqlc.narg(team_id))
  AND (sqlc.narg(environment_id)::uuid IS NULL OR instances.environment_id = sqlc.narg(environment_id))
  AND (sqlc.narg(requested_by)::uuid IS NULL OR change_requests.requested_by = sqlc.narg(requested_by))
  AND (NOT @approvable::boolean OR (change_requests.status = 'awaiting_approval' AND change_requests.approved_at IS NULL
    AND change_requests.requested_action IS NULL
    AND (sqlc.narg(not_requested_by)::uuid IS NULL OR change_requests.requested_by IS DISTINCT FROM sqlc.narg(not_requested_by))))
ORDER BY
  CASE WHEN @oldest_first::boolean THEN change_requests.created_at END,
  change_requests.created_at DESC, change_requests.id
LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: CountChangeRequests :one
-- The filters are those of ListChangeRequests.
SELECT count(*)
FROM change_requests JOIN instances ON instances.id = change_requests.instance_id
WHERE (@everything::boolean OR instances.team_id = ANY(@viewer_teams::uuid[]))
  AND (sqlc.narg(statuses)::text[] IS NULL OR change_requests.status = ANY(sqlc.narg(statuses)))
  AND (sqlc.narg(instance_id)::uuid IS NULL OR change_requests.instance_id = sqlc.narg(instance_id))
  AND (sqlc.narg(team_id)::uuid IS NULL OR instances.team_id = sqlc.narg(team_id))
  AND (sqlc.narg(environment_id)::uuid IS NULL OR instances.environment_id = sqlc.narg(environment_id))
  AND (sqlc.narg(requested_by)::uuid IS NULL OR change_requests.requested_by = sqlc.narg(requested_by))
  AND (NOT @approvable::boolean OR (change_requests.status = 'awaiting_approval' AND change_requests.approved_at IS NULL
    AND change_requests.requested_action IS NULL
    AND (sqlc.narg(not_requested_by)::uuid IS NULL OR change_requests.requested_by IS DISTINCT FROM sqlc.narg(not_requested_by))));
