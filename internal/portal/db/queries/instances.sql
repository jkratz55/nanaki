-- An instance is live unless its status is deleted or rejected (SPEC §13.5).

-- What Agents report -------------------------------------------------------

-- name: LockLiveInstance :one
SELECT * FROM instances
WHERE cluster_id = @cluster_id AND namespace = @namespace AND name = @name AND status NOT IN ('deleted', 'rejected')
FOR UPDATE;

-- name: FindInstanceIdentity :one
SELECT cluster_id, namespace, name, status FROM instances WHERE id = @id;

-- name: ListObservedInstances :many
SELECT namespace, name, resource_kind, foreign_observed FROM instances
WHERE cluster_id = @cluster_id AND (observed IS NOT NULL OR foreign_observed IS NOT NULL) AND status NOT IN ('deleted', 'rejected')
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

-- name: SetForeignObserved :exec
UPDATE instances SET foreign_observed = @foreign_observed, updated_at = now() WHERE id = @id;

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

-- Provisioning -------------------------------------------------------------

-- name: LockInstance :one
SELECT * FROM instances WHERE id = @id FOR UPDATE;

-- name: LockEnvironmentForUse :exec
-- Until the transaction ends, the environment stays as it is. The cluster is locked too,
-- like the foreign key will do it, but before an Agent's report can be waiting for the
-- same name.
SELECT 1 FROM environments JOIN clusters ON clusters.id = environments.cluster_id
WHERE environments.id = @id FOR SHARE OF environments FOR KEY SHARE OF clusters;

-- name: LockTeamForUse :exec
SELECT 1 FROM teams WHERE id = @id FOR SHARE;

-- name: LockVersionsForUse :exec
-- Lets others use versions as well, but nobody change one (SPEC §14.9.1).
SELECT pg_advisory_xact_lock_shared(hashtextextended('nanaki:versions', 0));

-- name: LockDragonflyLicence :exec
SELECT pg_advisory_xact_lock(hashtextextended('nanaki:dragonfly-vcpus', 0));

-- name: IsInstanceNameTaken :one
-- By a managed instance of the cluster, or by any in the namespace (SPEC §6.2 rule 3).
SELECT EXISTS (
  SELECT 1 FROM instances
  WHERE cluster_id = @cluster_id AND name = @name AND (managed OR namespace = @namespace)
    AND status NOT IN ('deleted', 'rejected')
);

-- name: InsertManagedInstance :one
-- Returns no row if the name is taken.
INSERT INTO instances (id, cluster_id, environment_id, namespace, name, engine, resource_kind, managed, team_id, team_source,
  cost_center_id, status, desired_spec, version, memory_mb, replicas, vcpus, created_by)
VALUES (@id, @cluster_id, @environment_id, @namespace, @name, @engine, @resource_kind, true, @team_id, 'spec',
  @cost_center_id, 'requested', @desired_spec, @version, @memory_mb, @replicas, @vcpus, @created_by)
ON CONFLICT DO NOTHING RETURNING *;

-- name: InsertIndexedInstance :one
-- For an instance whose file was found in the fleet repository. It may have been observed
-- already. Returns no row if the name is taken.
INSERT INTO instances (id, cluster_id, environment_id, namespace, name, engine, resource_kind, managed, team_source, status,
  observed, observed_uid, observed_at, observed_change_id, first_ready_at, foreign_observed)
VALUES (@id, @cluster_id, @environment_id, @namespace, @name, @engine, @resource_kind, true, 'spec', 'provisioning',
  @observed, @observed_uid, @observed_at, @observed_change_id, @first_ready_at, @foreign_observed)
ON CONFLICT DO NOTHING RETURNING *;

-- name: RetireInstance :exec
UPDATE instances SET status = 'deleted', deleted_at = now(), observed = NULL, observed_uid = NULL, observed_change_id = NULL,
  updated_at = now()
WHERE id = @id;

-- name: ManageInstance :one
UPDATE instances SET managed = true, environment_id = @environment_id, updated_at = now() WHERE id = @id RETURNING *;

-- name: UpdateDesiredInstance :exec
UPDATE instances SET status = @status, desired_spec = @desired_spec, render_inputs = @render_inputs, git_path = @git_path,
  git_commit = @git_commit, git_present = @git_present, manifest_drift = @manifest_drift, version = @version,
  memory_mb = @memory_mb, replicas = @replicas, vcpus = @vcpus, team_id = @team_id, team_source = @team_source,
  cost_center_id = @cost_center_id, deleted_at = @deleted_at, updated_at = now()
WHERE id = @id;

-- name: ListDragonflyUsage :many
-- What live Dragonfly instances take of the licence. One that is only requested is left
-- out, because ListPendingDragonflyChanges has it.
SELECT instances.id, instances.name, instances.version, instances.vcpus, instances.managed, clusters.name AS cluster_name
FROM instances JOIN clusters ON clusters.id = instances.cluster_id
WHERE instances.engine = 'dragonfly' AND instances.vcpus IS NOT NULL AND instances.status NOT IN ('deleted', 'rejected')
  AND NOT EXISTS (SELECT 1 FROM change_requests c
    WHERE c.instance_id = instances.id AND c.type = 'create' AND c.status IN ('pending', 'pr_open', 'awaiting_approval'))
ORDER BY instances.vcpus DESC, instances.name, instances.id;

-- name: ListPendingDragonflyChanges :many
SELECT c.spec_before, c.spec_after FROM change_requests c JOIN instances i ON i.id = c.instance_id
WHERE i.engine = 'dragonfly' AND c.type IN ('create', 'update') AND c.status IN ('pending', 'pr_open', 'awaiting_approval');

-- name: AssignInstance :exec
UPDATE instances SET team_id = @team_id, team_source = @team_source, cost_center_id = @cost_center_id, updated_at = now()
WHERE id = @id;

-- name: CountInstancesByStatus :many
SELECT engine, status, managed, count(*) FROM instances WHERE status NOT IN ('deleted', 'rejected') GROUP BY engine, status, managed;
