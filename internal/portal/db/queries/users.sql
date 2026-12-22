-- name: LockUserBySubject :one
SELECT * FROM users WHERE subject = @subject::text FOR UPDATE;

-- name: ClaimUser :one
-- Gives a user who was created before their first login (SPEC §13.3.3) their subject.
UPDATE users SET subject = @subject::text WHERE email = @email AND subject IS NULL RETURNING *;

-- name: InsertUser :one
-- Returns no row if the subject or the e-mail address exists.
INSERT INTO users (id, subject, email, display_name) VALUES (@id, @subject::text, @email, @display_name)
ON CONFLICT DO NOTHING RETURNING *;

-- name: UpdateUserFromLogin :one
-- Keeps the old e-mail address if another user has the new one.
UPDATE users SET
  email = CASE WHEN EXISTS (SELECT 1 FROM users other WHERE other.email = @email AND other.id <> users.id)
               THEN users.email ELSE @email END,
  display_name = @display_name,
  is_admin = @is_admin,
  last_login_at = @now::timestamptz
WHERE users.id = @id RETURNING *;

-- name: GetIdentityBySubject :one
-- email is the address that the identity provider knows.
SELECT sqlc.embed(users), teams.team_ids, teams.roles,
  EXISTS (SELECT 1 FROM users other WHERE other.email = @email AND other.id <> users.id) AS email_taken
FROM users CROSS JOIN LATERAL (
  SELECT coalesce(array_agg(team_id::text ORDER BY team_id), '{}')::text[] AS team_ids,
         coalesce(array_agg(role ORDER BY team_id), '{}')::text[] AS roles
  FROM team_members WHERE user_id = users.id
) teams
WHERE users.subject = @subject::text;

-- name: ListTeamsOfUser :many
SELECT teams.id, teams.slug, teams.name, team_members.role
FROM team_members JOIN teams ON teams.id = team_members.team_id
WHERE team_members.user_id = @user_id ORDER BY teams.name, teams.id;
