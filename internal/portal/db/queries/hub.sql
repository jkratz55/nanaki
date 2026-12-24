-- name: GetClusterByToken :one
-- Returns no row if there is no such token, or it was revoked.
SELECT cluster_tokens.id AS token_id, clusters.id AS cluster_id, clusters.name AS cluster_name
FROM cluster_tokens JOIN clusters ON clusters.id = cluster_tokens.cluster_id
WHERE cluster_tokens.token_hash = @token_hash AND cluster_tokens.revoked_at IS NULL;

-- name: TouchClusterToken :exec
-- Writes at most once a minute.
UPDATE cluster_tokens SET last_used_at = now()
WHERE id = @id AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');

-- name: ConnectCluster :exec
UPDATE clusters SET connected = true, connection_id = @connection_id::uuid, session_id = @session_id::text,
  connected_replica = @replica::text, connected_from = @address, connected_at = now(), last_heartbeat_at = now(),
  agent_version = @agent_version::text, kubernetes_version = @kubernetes_version::text, capabilities = @capabilities
WHERE id = @id;

-- name: IsClusterConnected :one
-- Returns no row if the token that the Agent has used is no longer good, or the cluster
-- was deleted.
SELECT clusters.connected
FROM clusters JOIN cluster_tokens ON cluster_tokens.cluster_id = clusters.id
WHERE clusters.id = @id AND cluster_tokens.id = @token_id AND cluster_tokens.revoked_at IS NULL;

-- name: RecordHeartbeat :execrows
-- Changes nothing if there is a newer connection.
UPDATE clusters SET last_heartbeat_at = now(), connected = true
WHERE id = @id AND connection_id = @connection_id::uuid;

-- name: DisconnectCluster :execrows
-- Changes nothing if there is a newer connection.
UPDATE clusters SET connected = false, disconnected_at = now()
WHERE id = @id AND connection_id = @connection_id::uuid AND connected;

-- name: DisconnectSilentClusters :many
UPDATE clusters SET connected = false, disconnected_at = now()
WHERE connected AND (last_heartbeat_at IS NULL OR last_heartbeat_at < now() - make_interval(secs => @seconds::double precision))
RETURNING id, name;

-- name: LockConnection :one
-- Returns no row if there is a newer connection. Until the transaction ends, there cannot
-- be one.
SELECT id FROM clusters WHERE id = @id AND connection_id = @connection_id::uuid FOR SHARE;

-- name: RecordSnapshot :exec
UPDATE clusters SET last_snapshot_at = now() WHERE id = @id;
