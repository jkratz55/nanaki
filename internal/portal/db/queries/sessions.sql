-- name: InsertLoginState :exec
INSERT INTO login_states (state, nonce, code_verifier, return_to, expires_at)
VALUES (@state, @nonce, @code_verifier, @return_to, @expires_at);

-- name: TakeLoginState :one
-- A login state can be used once.
DELETE FROM login_states WHERE state = @state RETURNING *;

-- name: InsertSession :exec
INSERT INTO sessions (id_hash, user_id, csrf_token, id_token, created_at, last_seen_at, expires_at)
VALUES (@id_hash, @user_id, @csrf_token, @id_token, @now::timestamptz, @now, @expires_at);

-- name: GetIdentityBySession :one
SELECT sqlc.embed(users), sessions.csrf_token, sessions.last_seen_at, teams.team_ids, teams.roles
FROM sessions JOIN users ON users.id = sessions.user_id CROSS JOIN LATERAL (
  SELECT coalesce(array_agg(team_id::text ORDER BY team_id), '{}')::text[] AS team_ids,
         coalesce(array_agg(role ORDER BY team_id), '{}')::text[] AS roles
  FROM team_members WHERE user_id = users.id
) teams
WHERE sessions.id_hash = @id_hash AND sessions.expires_at > @now::timestamptz
  AND sessions.last_seen_at > @idle_since::timestamptz;

-- name: TouchSession :exec
-- Never moves backwards, whatever the clocks of the replicas say.
UPDATE sessions SET last_seen_at = greatest(last_seen_at, @now::timestamptz) WHERE id_hash = @id_hash;

-- name: DeleteSession :one
DELETE FROM sessions WHERE id_hash = @id_hash RETURNING id_token;

-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= @now::timestamptz OR last_seen_at <= @idle_since::timestamptz;

-- name: DeleteExpiredLoginStates :execrows
DELETE FROM login_states WHERE expires_at <= @now::timestamptz;
