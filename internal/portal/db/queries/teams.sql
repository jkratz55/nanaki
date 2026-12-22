-- name: ListTeams :many
-- All teams, or only those that the viewer belongs to. With an ID, only that one.
SELECT sqlc.embed(teams), cost_centers.code AS cost_center_code, cost_centers.name AS cost_center_name,
  (SELECT count(*) FROM team_members m WHERE m.team_id = teams.id) AS member_count,
  (SELECT count(*) FROM instances i WHERE i.team_id = teams.id AND i.status NOT IN ('deleted', 'rejected')) AS instance_count,
  viewer.role AS viewer_role
FROM teams
  LEFT JOIN cost_centers ON cost_centers.id = teams.default_cost_center_id
  LEFT JOIN team_members viewer ON viewer.team_id = teams.id AND viewer.user_id = @viewer_id
WHERE (@everything::boolean OR viewer.role IS NOT NULL) AND (sqlc.narg(id)::uuid IS NULL OR teams.id = sqlc.narg(id))
ORDER BY teams.name, teams.id;

-- name: LockTeam :one
-- Also taken for changes to the members, so that two of them cannot remove an owner
-- each.
SELECT * FROM teams WHERE id = @id FOR UPDATE;

-- name: GetTeam :one
SELECT * FROM teams WHERE id = @id;

-- name: FindTeam :one
SELECT * FROM teams WHERE slug = @slug;

-- name: InsertTeam :one
-- Returns no row if the slug is taken.
INSERT INTO teams (id, slug, name, default_cost_center_id, active)
VALUES (@id, @slug, @name, @default_cost_center_id, @active)
ON CONFLICT DO NOTHING RETURNING *;

-- name: UpdateTeam :one
UPDATE teams SET name = @name, default_cost_center_id = @default_cost_center_id, active = @active, updated_at = now()
WHERE id = @id RETURNING *;

-- name: GetCostCenter :one
SELECT * FROM cost_centers WHERE id = @id;

-- name: HasTeamInstances :one
SELECT EXISTS (SELECT 1 FROM instances WHERE team_id = @team_id::uuid AND status NOT IN ('deleted', 'rejected'));

-- name: ListTeamMembers :many
SELECT sqlc.embed(users), team_members.role
FROM team_members JOIN users ON users.id = team_members.user_id
WHERE team_members.team_id = @team_id ORDER BY users.email;

-- name: UpsertTeamMember :exec
INSERT INTO team_members (team_id, user_id, role, added_by) VALUES (@team_id, @user_id, @role, @added_by)
ON CONFLICT (team_id, user_id) DO UPDATE SET role = excluded.role;

-- name: DeleteTeamMember :exec
DELETE FROM team_members WHERE team_id = @team_id AND user_id = @user_id;

-- name: EnsureUser :one
-- Returns the user with this e-mail address, who may never have signed in (SPEC §13.3.3).
-- The update changes nothing, but without it an existing row would not be returned.
INSERT INTO users (id, email) VALUES (@id, @email)
ON CONFLICT (email) DO UPDATE SET email = users.email RETURNING *;

-- name: LockUser :one
SELECT * FROM users WHERE id = @id FOR UPDATE;

-- name: SetUserAdmin :one
UPDATE users SET is_admin = @is_admin WHERE id = @id RETURNING *;

-- name: ListUsers :many
SELECT sqlc.embed(users), (SELECT count(*) FROM team_members m WHERE m.user_id = users.id) AS team_count
FROM users
WHERE (position(lower(@text::text) IN lower(email::text)) > 0 OR position(lower(@text) IN lower(display_name)) > 0)
  AND (sqlc.narg(is_admin)::boolean IS NULL OR is_admin = sqlc.narg(is_admin))
ORDER BY email LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: CountUsers :one
SELECT count(*) FROM users
WHERE (position(lower(@text::text) IN lower(email::text)) > 0 OR position(lower(@text) IN lower(display_name)) > 0)
  AND (sqlc.narg(is_admin)::boolean IS NULL OR is_admin = sqlc.narg(is_admin));

-- name: ListAdmins :many
SELECT * FROM users WHERE is_admin ORDER BY email;
