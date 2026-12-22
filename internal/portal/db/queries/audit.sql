-- name: InsertAuditEntry :exec
INSERT INTO audit_log (id, actor_id, actor_email, action, target_type, target_id, target_name,
                       instance_id, team_id, cluster_id, outcome, details, request_id, source_ip, user_agent)
VALUES (@id, @actor_id, @actor_email, @action, @target_type, @target_id, @target_name,
        @instance_id, @team_id, @cluster_id, @outcome, @details, @request_id, @source_ip, @user_agent);

-- name: FinishAuditEntry :execrows
-- Sets the outcome of an entry that was written before it was known.
UPDATE audit_log SET outcome = @outcome, details = details - 'pending'
WHERE id = @id AND details ? 'pending';
