-- name: RecordWebhook :exec
INSERT INTO git_state (id, last_webhook_at) VALUES (true, now())
ON CONFLICT (id) DO UPDATE SET last_webhook_at = excluded.last_webhook_at;

-- name: HastenChangeRequest :execrows
-- Lets the GitOps worker look at the change request of a pull request at once.
UPDATE change_requests SET next_attempt_at = now()
WHERE pr_id = @pr_id::bigint AND status IN ('pending', 'pr_open', 'awaiting_approval', 'merged');
