-- An instance is live unless its status is deleted or rejected (SPEC §13.5).

-- Cost centers -----------------------------------------------------------

-- name: ListCostCenters :many
SELECT * FROM cost_centers ORDER BY code;

-- name: LockCostCenter :one
SELECT * FROM cost_centers WHERE id = @id FOR UPDATE;

-- name: FindCostCenter :one
SELECT * FROM cost_centers WHERE code = @code;

-- name: InsertCostCenter :one
-- Returns no row if the code is taken.
INSERT INTO cost_centers (id, code, name, active) VALUES (@id, @code, @name, @active)
ON CONFLICT DO NOTHING RETURNING *;

-- name: UpdateCostCenter :one
UPDATE cost_centers SET name = @name, active = @active, updated_at = now() WHERE id = @id RETURNING *;

-- Versions ---------------------------------------------------------------

-- name: LockVersions :exec
-- Held until the transaction ends. Changing the default version concerns two rows.
SELECT pg_advisory_xact_lock(hashtextextended('nanaki:versions', 0));

-- name: ListVersions :many
SELECT * FROM versions ORDER BY engine, version;

-- name: GetVersion :one
SELECT * FROM versions WHERE id = @id;

-- name: FindVersion :one
SELECT * FROM versions WHERE engine = @engine AND version = @version;

-- name: IsVersionInUse :one
-- Whether a live managed instance has the version, or will have it once an open
-- change request has been carried out.
SELECT (EXISTS (
  SELECT 1 FROM instances
  WHERE managed AND engine = @engine::text AND version = @version::text AND status NOT IN ('deleted', 'rejected')
) OR EXISTS (
  SELECT 1 FROM change_requests
  WHERE status IN ('pending', 'pr_open', 'awaiting_approval', 'merged')
    AND spec_after ->> 'engine' = @engine AND spec_after ->> 'version' = @version
))::boolean AS in_use;

-- name: ClearDefaultVersion :exec
UPDATE versions SET is_default = false, updated_at = now() WHERE engine = @engine AND is_default AND id <> @except_id;

-- name: InsertVersion :one
-- Returns no row if the engine has this version already.
INSERT INTO versions (id, engine, version, image, status, is_default, notes, license_note, counts_toward_vcpu_limit)
VALUES (@id, @engine, @version, @image, @status, @is_default, @notes, @license_note, @counts_toward_vcpu_limit)
ON CONFLICT (engine, version) DO NOTHING RETURNING *;

-- name: UpdateVersion :one
UPDATE versions SET image = @image, status = @status, is_default = @is_default, notes = @notes,
  license_note = @license_note, counts_toward_vcpu_limit = @counts_toward_vcpu_limit, updated_at = now()
WHERE id = @id RETURNING *;

-- Config keys ------------------------------------------------------------

-- name: ListConfigKeys :many
SELECT * FROM config_keys ORDER BY engine DESC, key;

-- name: LockConfigKey :one
SELECT * FROM config_keys WHERE id = @id FOR UPDATE;

-- name: FindConfigKey :one
SELECT * FROM config_keys WHERE engine = @engine AND key = @key;

-- name: InsertConfigKey :one
-- Returns no row if the engine has this key already.
INSERT INTO config_keys (id, engine, key, value_type, enum_values, min_value, max_value, pattern, description, status)
VALUES (@id, @engine, @key, @value_type, @enum_values, @min_value, @max_value, @pattern, @description, @status)
ON CONFLICT DO NOTHING RETURNING *;

-- name: UpdateConfigKey :one
UPDATE config_keys SET enum_values = @enum_values, min_value = @min_value, max_value = @max_value, pattern = @pattern,
  description = @description, status = @status, updated_at = now()
WHERE id = @id RETURNING *;

-- Clusters ---------------------------------------------------------------

-- name: ListClusters :many
-- With an ID, only that one.
SELECT sqlc.embed(clusters),
  (SELECT count(*) FROM instances i WHERE i.cluster_id = clusters.id AND i.managed
    AND i.status NOT IN ('deleted', 'rejected')) AS managed_instances,
  (SELECT count(*) FROM instances i WHERE i.cluster_id = clusters.id AND NOT i.managed
    AND i.status NOT IN ('deleted', 'rejected')) AS unmanaged_instances
FROM clusters WHERE sqlc.narg(id)::uuid IS NULL OR id = sqlc.narg(id)
ORDER BY clusters.name;

-- name: LockCluster :one
SELECT * FROM clusters WHERE id = @id FOR UPDATE;

-- name: FindCluster :one
SELECT * FROM clusters WHERE name = @name;

-- name: InsertCluster :one
-- Returns no row if the name is taken.
INSERT INTO clusters (id, name, display_name, description) VALUES (@id, @name, @display_name, @description)
ON CONFLICT DO NOTHING RETURNING *;

-- name: UpdateCluster :one
UPDATE clusters SET display_name = @display_name, description = @description, updated_at = now()
WHERE id = @id RETURNING *;

-- name: IsClusterInUse :one
SELECT (EXISTS (SELECT 1 FROM environments e WHERE e.cluster_id = @id)
  OR EXISTS (SELECT 1 FROM instances i WHERE i.cluster_id = @id AND i.managed AND i.status NOT IN ('deleted', 'rejected')))::boolean AS in_use;

-- name: DeleteInstancesOfCluster :exec
DELETE FROM instances WHERE cluster_id = @cluster_id;

-- name: DeleteCluster :exec
DELETE FROM clusters WHERE id = @id;

-- Cluster tokens ---------------------------------------------------------

-- name: ListClusterTokens :many
SELECT sqlc.embed(cluster_tokens), users.email AS creator_email, users.display_name AS creator_name
FROM cluster_tokens LEFT JOIN users ON users.id = cluster_tokens.created_by
WHERE cluster_tokens.cluster_id = @cluster_id ORDER BY cluster_tokens.created_at DESC, cluster_tokens.id;

-- name: InsertClusterToken :one
INSERT INTO cluster_tokens (id, cluster_id, token_hash, description, created_by)
VALUES (@id, @cluster_id, @token_hash, @description, @created_by) RETURNING *;

-- name: RevokeClusterToken :one
-- Returns no row if the cluster has no such token, or it was revoked before.
UPDATE cluster_tokens SET revoked_at = now() WHERE id = @id AND cluster_id = @cluster_id AND revoked_at IS NULL RETURNING *;

-- name: ClusterTokenExists :one
SELECT EXISTS (SELECT 1 FROM cluster_tokens WHERE id = @id AND cluster_id = @cluster_id);

-- Environments -----------------------------------------------------------

-- name: ListEnvironments :many
-- With an ID, only that one.
SELECT sqlc.embed(environments), clusters.name AS cluster_name, clusters.display_name AS cluster_display_name,
  clusters.connected AS cluster_connected
FROM environments JOIN clusters ON clusters.id = environments.cluster_id
WHERE sqlc.narg(id)::uuid IS NULL OR environments.id = sqlc.narg(id)
ORDER BY environments.sort_order, environments.name;

-- name: LockEnvironment :one
SELECT * FROM environments WHERE id = @id FOR UPDATE;

-- name: GetEnvironment :one
SELECT * FROM environments WHERE id = @id;

-- name: FindEnvironment :one
SELECT * FROM environments WHERE name = @name;

-- name: InsertEnvironment :one
-- Returns no row if the name or the cluster is taken.
INSERT INTO environments (id, name, display_name, cluster_id, settings, active, sort_order)
VALUES (@id, @name, @display_name, @cluster_id, @settings, @active, @sort_order)
ON CONFLICT DO NOTHING RETURNING *;

-- name: AdoptInstancesOfCluster :exec
-- Instances found before the cluster had an environment belong to it too.
UPDATE instances SET environment_id = @environment_id::uuid, updated_at = now()
WHERE cluster_id = @cluster_id AND NOT managed AND environment_id IS NULL;

-- name: UpdateEnvironment :one
UPDATE environments SET display_name = @display_name, settings = @settings, active = @active, sort_order = @sort_order,
  version = version + 1, updated_at = now()
WHERE id = @id RETURNING *;

-- name: LockKeyVaults :exec
-- Makes changes of Key Vault settings wait for each other until the end of the transaction,
-- since each has to see those of all environments.
SELECT pg_advisory_xact_lock(hashtextextended('nanaki:key-vaults', 0));

-- name: HasManagedInstances :one
-- Whether there are any in another namespace than the one given.
SELECT EXISTS (
  SELECT 1 FROM instances
  WHERE environment_id = @environment_id AND engine = @engine AND managed AND status NOT IN ('deleted', 'rejected')
    AND namespace <> @except_namespace
);
