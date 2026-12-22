-- An instance is live unless its status is deleted or rejected (SPEC §13.5).

-- What Agents report -------------------------------------------------------

-- name: LockLiveInstance :one
SELECT * FROM instances
WHERE cluster_id = @cluster_id AND namespace = @namespace AND name = @name AND status NOT IN ('deleted', 'rejected')
FOR UPDATE;

-- name: FindInstanceIdentity :one
SELECT cluster_id, namespace, name, status FROM instances WHERE id = @id;

-- name: ListObservedInstances :many
SELECT namespace, name, resource_kind FROM instances
WHERE cluster_id = @cluster_id AND observed IS NOT NULL AND status NOT IN ('deleted', 'rejected')
ORDER BY namespace, name;

-- name: GetEnvironmentOfCluster :one
SELECT id FROM environments WHERE cluster_id = @cluster_id;

-- name: LockActiveTeam :one
-- Until the transaction ends, the team stays active.
SELECT id FROM teams WHERE slug = @slug AND active FOR SHARE;

-- name: SummarizeChanges :one
-- What the change requests of an instance say about its status (SPEC §6.9).
SELECT
  COALESCE((SELECT c.status FROM change_requests c WHERE c.instance_id = @instance_id AND c.type = 'create'
    ORDER BY c.created_at DESC LIMIT 1), '')::text AS create_status,
  EXISTS (SELECT 1 FROM change_requests c
    WHERE c.instance_id = @instance_id AND c.type = 'delete' AND c.status = 'merged')::boolean AS delete_merged,
  EXISTS (SELECT 1 FROM change_requests c WHERE c.instance_id = @instance_id AND c.status = 'merged')::boolean AS any_merged;

-- name: InsertObservedInstance :one
-- Returns no row if a live instance has the name.
INSERT INTO instances (id, cluster_id, environment_id, namespace, name, engine, resource_kind, managed, status)
VALUES (@id, @cluster_id, @environment_id, @namespace, @name, @engine, @resource_kind, false, 'provisioning')
ON CONFLICT DO NOTHING RETURNING *;

-- name: UpdateObservedInstance :exec
UPDATE instances SET status = @status, observed = @observed, observed_uid = @observed_uid, observed_at = @observed_at,
  observed_change_id = @observed_change_id, first_ready_at = @first_ready_at, version = @version, memory_mb = @memory_mb,
  replicas = @replicas, vcpus = @vcpus, team_id = @team_id, team_source = @team_source, deleted_at = @deleted_at,
  updated_at = now()
WHERE id = @id;

-- Reading ------------------------------------------------------------------

-- name: ListInstances :many
-- Those that the filters match and the viewer may see. The versions 8.9 and 8.12 are
-- sorted as people expect.
SELECT sqlc.embed(instances), clusters.name AS cluster_name, clusters.connected AS cluster_connected,
  clusters.last_heartbeat_at AS cluster_last_heartbeat_at, clusters.disconnected_at AS cluster_disconnected_at,
  teams.slug AS team_slug, teams.name AS team_name, cost_centers.code AS cost_center_code, cost_centers.name AS cost_center_name
FROM instances
  JOIN clusters ON clusters.id = instances.cluster_id
  LEFT JOIN environments ON environments.id = instances.environment_id
  LEFT JOIN teams ON teams.id = instances.team_id
  LEFT JOIN cost_centers ON cost_centers.id = instances.cost_center_id
WHERE (@everything::boolean OR instances.team_id = ANY(@viewer_teams::uuid[]))
  AND (@include_deleted::boolean OR instances.status NOT IN ('deleted', 'rejected'))
  AND (sqlc.narg(statuses)::text[] IS NULL OR instances.status = ANY(sqlc.narg(statuses)))
  AND (sqlc.narg(engine)::text IS NULL OR instances.engine = sqlc.narg(engine))
  AND (sqlc.narg(environment_id)::uuid IS NULL OR instances.environment_id = sqlc.narg(environment_id))
  AND (sqlc.narg(environment)::text IS NULL OR environments.name = sqlc.narg(environment))
  AND (sqlc.narg(cluster_id)::uuid IS NULL OR instances.cluster_id = sqlc.narg(cluster_id))
  AND (sqlc.narg(team_id)::uuid IS NULL OR instances.team_id = sqlc.narg(team_id))
  AND (sqlc.narg(managed)::boolean IS NULL OR instances.managed = sqlc.narg(managed))
  AND (sqlc.narg(name)::text IS NULL OR instances.name = sqlc.narg(name))
  AND position(lower(@text::text) IN lower(instances.name)) > 0
ORDER BY
  CASE WHEN @sort::text = '-name' THEN instances.name END DESC,
  CASE WHEN @sort = 'createdAt' THEN instances.created_at END,
  CASE WHEN @sort = '-createdAt' THEN instances.created_at END DESC,
  CASE WHEN @sort = 'status' THEN instances.status END,
  CASE WHEN @sort = '-status' THEN instances.status END DESC,
  CASE WHEN @sort = 'memoryMb' THEN instances.memory_mb END,
  CASE WHEN @sort = '-memoryMb' THEN instances.memory_mb END DESC NULLS LAST,
  CASE WHEN @sort = 'version' THEN string_to_array(substring(instances.version from '^[0-9]+(?:[.][0-9]+)*'), '.')::numeric[] END,
  CASE WHEN @sort = '-version' THEN string_to_array(substring(instances.version from '^[0-9]+(?:[.][0-9]+)*'), '.')::numeric[] END DESC NULLS LAST,
  instances.name, clusters.name, instances.namespace, instances.created_at DESC, instances.id
LIMIT sqlc.arg(max_rows) OFFSET sqlc.arg(skip);

-- name: CountInstances :one
-- The filters are those of ListInstances.
SELECT count(*)
FROM instances LEFT JOIN environments ON environments.id = instances.environment_id
WHERE (@everything::boolean OR instances.team_id = ANY(@viewer_teams::uuid[]))
  AND (@include_deleted::boolean OR instances.status NOT IN ('deleted', 'rejected'))
  AND (sqlc.narg(statuses)::text[] IS NULL OR instances.status = ANY(sqlc.narg(statuses)))
  AND (sqlc.narg(engine)::text IS NULL OR instances.engine = sqlc.narg(engine))
  AND (sqlc.narg(environment_id)::uuid IS NULL OR instances.environment_id = sqlc.narg(environment_id))
  AND (sqlc.narg(environment)::text IS NULL OR environments.name = sqlc.narg(environment))
  AND (sqlc.narg(cluster_id)::uuid IS NULL OR instances.cluster_id = sqlc.narg(cluster_id))
  AND (sqlc.narg(team_id)::uuid IS NULL OR instances.team_id = sqlc.narg(team_id))
  AND (sqlc.narg(managed)::boolean IS NULL OR instances.managed = sqlc.narg(managed))
  AND (sqlc.narg(name)::text IS NULL OR instances.name = sqlc.narg(name))
  AND position(lower(@text::text) IN lower(instances.name)) > 0;

-- name: GetInstance :one
SELECT sqlc.embed(instances), clusters.name AS cluster_name, clusters.connected AS cluster_connected,
  clusters.last_heartbeat_at AS cluster_last_heartbeat_at, clusters.disconnected_at AS cluster_disconnected_at,
  teams.slug AS team_slug, teams.name AS team_name, cost_centers.code AS cost_center_code, cost_centers.name AS cost_center_name
FROM instances
  JOIN clusters ON clusters.id = instances.cluster_id
  LEFT JOIN teams ON teams.id = instances.team_id
  LEFT JOIN cost_centers ON cost_centers.id = instances.cost_center_id
WHERE instances.id = @id;

-- name: ListOpenChanges :many
-- The change request of each instance that is still in progress: the one waiting to be
-- merged, of which there is at most one, or else the last one merged.
SELECT DISTINCT ON (instance_id) instance_id, id, type, status, pr_url FROM change_requests
WHERE instance_id = ANY(@instance_ids::uuid[]) AND status IN ('pending', 'pr_open', 'awaiting_approval', 'merged')
ORDER BY instance_id, (status = 'merged'), merged_at DESC, created_at DESC, id;

-- name: FindActiveOperation :one
-- The one that changes something, of which there is at most one.
SELECT id, kind, status, created_at FROM operations
WHERE instance_id = @instance_id AND status IN ('queued', 'dispatched', 'running')
  AND kind IN ('restart', 'flush', 'rotate_credentials');
