-- The schema of SPEC §13.5.
--
-- Migrations only go forward. Two versions of the Portal run side by side during
-- a rolling update, so a migration must leave the schema usable by the previous
-- version (SPEC §19.7).

-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

-- Identity ---------------------------------------------------------------
CREATE TABLE users (
  id            uuid PRIMARY KEY,
  subject       text UNIQUE,              -- OIDC "sub"; NULL until first login
  email         citext NOT NULL UNIQUE,
  display_name  text NOT NULL DEFAULT '',
  is_admin      boolean NOT NULL DEFAULT false,
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_login_at timestamptz
);

CREATE TABLE sessions (
  id_hash      bytea PRIMARY KEY,         -- SHA-256 of the cookie value
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token   text NOT NULL,
  id_token     text NOT NULL,             -- kept for RP-initiated logout
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE login_states (
  state         text PRIMARY KEY,
  nonce         text NOT NULL,
  code_verifier text NOT NULL,
  return_to     text NOT NULL,
  expires_at    timestamptz NOT NULL
);

-- Catalog ----------------------------------------------------------------
CREATE TABLE cost_centers (
  id         uuid PRIMARY KEY,
  code       text NOT NULL UNIQUE
             CHECK (code ~ '^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$'),
  name       text NOT NULL,
  active     boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE teams (
  id                     uuid PRIMARY KEY,
  slug                   text NOT NULL UNIQUE
                         CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
  name                   text NOT NULL,
  default_cost_center_id uuid REFERENCES cost_centers(id),
  active                 boolean NOT NULL DEFAULT true,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE team_members (
  team_id  uuid NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
  user_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role     text NOT NULL CHECK (role IN ('member', 'owner')),
  added_by uuid REFERENCES users(id),
  added_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_members_user_idx ON team_members (user_id);

CREATE TABLE clusters (
  id                 uuid PRIMARY KEY,
  name               text NOT NULL UNIQUE
                     CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
  display_name       text NOT NULL,
  description        text NOT NULL DEFAULT '',
  -- connection state, written only by the agent hub
  connected          boolean NOT NULL DEFAULT false,
  session_id         text,
  connected_replica  text,
  connected_at       timestamptz,
  disconnected_at    timestamptz,
  last_heartbeat_at  timestamptz,
  last_snapshot_at   timestamptz,
  agent_version      text,
  kubernetes_version text,
  capabilities       jsonb NOT NULL DEFAULT '{}',
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cluster_tokens (
  id           uuid PRIMARY KEY,
  cluster_id   uuid NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE,     -- SHA-256 of the token
  description  text NOT NULL DEFAULT '',
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  revoked_at   timestamptz
);

CREATE TABLE environments (
  id           uuid PRIMARY KEY,
  name         text NOT NULL UNIQUE
               CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
  display_name text NOT NULL,
  cluster_id   uuid NOT NULL UNIQUE REFERENCES clusters(id),   -- D-06: one to one
  settings     jsonb NOT NULL,            -- instancespec.EnvironmentSettings
  active       boolean NOT NULL DEFAULT true,
  sort_order   integer NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE versions (
  id                       uuid PRIMARY KEY,
  engine                   text NOT NULL CHECK (engine IN ('redis', 'dragonfly')),
  version                  text NOT NULL,   -- semantic version, e.g. 8.12.2
  image                    text NOT NULL,   -- repository:tag
  status                   text NOT NULL CHECK (status IN ('active', 'deprecated', 'disabled')),
  is_default               boolean NOT NULL DEFAULT false,
  notes                    text NOT NULL DEFAULT '',
  license_note             text NOT NULL DEFAULT '',
  counts_toward_vcpu_limit boolean NOT NULL DEFAULT false,   -- D-29
  created_at               timestamptz NOT NULL DEFAULT now(),
  updated_at               timestamptz NOT NULL DEFAULT now(),
  UNIQUE (engine, version)
);
CREATE UNIQUE INDEX versions_one_default_per_engine ON versions (engine) WHERE is_default;

CREATE TABLE config_keys (
  id          uuid PRIMARY KEY,
  engine      text NOT NULL CHECK (engine IN ('redis', 'dragonfly')),
  key         text NOT NULL,
  value_type  text NOT NULL CHECK (value_type IN ('string', 'int', 'bool', 'enum')),
  enum_values text[] NOT NULL DEFAULT '{}',
  min_value   bigint,
  max_value   bigint,
  pattern     text,
  description text NOT NULL DEFAULT '',
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (engine, key)
);

-- Inventory --------------------------------------------------------------
CREATE TABLE instances (
  id                 uuid PRIMARY KEY,
  cluster_id         uuid NOT NULL REFERENCES clusters(id),
  environment_id     uuid REFERENCES environments(id),
  namespace          text NOT NULL,
  name               text NOT NULL,
  engine             text NOT NULL CHECK (engine IN ('redis', 'dragonfly')),
  resource_kind      text NOT NULL CHECK (resource_kind IN ('redis_instance', 'redis_ha_release', 'dragonfly')),
  managed            boolean NOT NULL,
  team_id            uuid REFERENCES teams(id),
  team_source        text NOT NULL DEFAULT 'none' CHECK (team_source IN ('none', 'spec', 'label', 'admin')),
  cost_center_id     uuid REFERENCES cost_centers(id),
  status             text NOT NULL CHECK (status IN ('requested', 'provisioning', 'ready', 'updating',
                       'degraded', 'failed', 'deleting', 'deleted', 'missing', 'rejected')),
  -- desired state cache (managed only); Git is the source of truth
  desired_spec       jsonb,
  render_inputs      jsonb,               -- environment settings + version entry used at the last Portal render
  git_path           text,
  git_commit         text,
  git_present        boolean NOT NULL DEFAULT false,
  manifest_drift     boolean NOT NULL DEFAULT false,
  -- observed state (from the Agent)
  observed           jsonb,               -- protojson of agentpb.Instance
  observed_uid       text,
  observed_at        timestamptz,
  observed_change_id uuid,
  first_ready_at     timestamptz,
  -- denormalised for listing; desired values when managed, observed otherwise
  version            text,
  memory_mb          integer,
  replicas           integer,
  vcpus              integer,             -- Dragonfly: shards x replicas
  created_by         uuid REFERENCES users(id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  deleted_at         timestamptz
);
-- No two live instances, managed or not, share a namespace and name.
CREATE UNIQUE INDEX instances_live_name_idx ON instances (cluster_id, namespace, name)
  WHERE status NOT IN ('deleted', 'rejected');
-- Managed instance names are unique per cluster across both engines (§6.2 rule 3).
CREATE UNIQUE INDEX instances_managed_name_idx ON instances (cluster_id, name)
  WHERE managed AND status NOT IN ('deleted', 'rejected');
CREATE INDEX instances_team_idx ON instances (team_id) WHERE deleted_at IS NULL;
CREATE INDEX instances_cluster_idx ON instances (cluster_id) WHERE deleted_at IS NULL;

-- Desired-state plane ----------------------------------------------------
CREATE TABLE change_requests (
  id                     uuid PRIMARY KEY,
  instance_id            uuid NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
  type                   text NOT NULL CHECK (type IN ('create', 'update', 'delete')),
  source                 text NOT NULL DEFAULT 'portal' CHECK (source IN ('portal', 'git')),
  status                 text NOT NULL CHECK (status IN ('pending', 'pr_open', 'awaiting_approval',
                           'merged', 'applied', 'declined', 'cancelled', 'failed', 'superseded')),
  merge_policy           text NOT NULL CHECK (merge_policy IN ('auto', 'approval')),
  spec_before            jsonb,
  spec_after             jsonb,           -- NULL for delete
  render_inputs          jsonb,
  overwrite_manual_edits boolean NOT NULL DEFAULT false,
  reason                 text NOT NULL DEFAULT '',   -- optional note from the requester
  requested_by           uuid REFERENCES users(id),
  -- Git and pull request
  branch                 text,
  base_commit            text,
  commit_sha             text,
  merge_commit           text,
  pr_id                  bigint,
  pr_url                 text,
  pr_version             integer,
  merge_blocked_reason   text,
  -- approval (D-16)
  approved_by            uuid REFERENCES users(id),  -- Portal approval
  approved_at            timestamptz,
  approval_source        text CHECK (approval_source IN ('portal', 'bitbucket')),
  bitbucket_approver     text,
  decided_by             uuid REFERENCES users(id),  -- who rejected or cancelled
  decision_comment       text,
  -- A cancel or reject asked for through the API. The worker carries it out (§13.6.6);
  -- API handlers never call Bitbucket themselves.
  requested_action       text CHECK (requested_action IN ('cancel', 'reject')),
  requested_action_at    timestamptz,
  -- worker bookkeeping
  attempts               integer NOT NULL DEFAULT 0,
  next_attempt_at        timestamptz NOT NULL DEFAULT now(),
  locked_by              text,
  locked_until           timestamptz,
  error                  text,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  merged_at              timestamptz,
  applied_at             timestamptz,
  closed_at              timestamptz
);
-- D-30: one change request awaiting merge per instance.
CREATE UNIQUE INDEX change_requests_one_open_per_instance ON change_requests (instance_id)
  WHERE status IN ('pending', 'pr_open', 'awaiting_approval');
CREATE INDEX change_requests_work_idx ON change_requests (next_attempt_at)
  WHERE status IN ('pending', 'pr_open', 'awaiting_approval', 'merged');
CREATE INDEX change_requests_instance_idx ON change_requests (instance_id, created_at DESC);
CREATE INDEX change_requests_pr_idx ON change_requests (pr_id) WHERE pr_id IS NOT NULL;

CREATE TABLE git_state (
  id             boolean PRIMARY KEY DEFAULT true CHECK (id),  -- single row
  indexed_commit            text,
  indexed_at                timestamptz,
  last_error                text,
  last_successful_push_at   timestamptz,   -- set by the worker after each successful branch push
  last_webhook_at           timestamptz,   -- set by the webhook endpoint on each verified delivery
  last_veto_reason          text,          -- most recent merge-check veto from Bitbucket
  last_veto_at              timestamptz
);

CREATE TABLE indexer_warnings (
  id          uuid PRIMARY KEY,
  path        text NOT NULL,
  commit      text NOT NULL,
  message     text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz
);

-- Operations plane -------------------------------------------------------
CREATE TABLE operations (
  id            uuid PRIMARY KEY,
  instance_id   uuid NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
  cluster_id    uuid NOT NULL REFERENCES clusters(id),
  kind          text NOT NULL CHECK (kind IN ('restart', 'flush', 'diagnostic',
                  'reveal_credentials', 'rotate_credentials')),
  params        jsonb NOT NULL DEFAULT '{}',
  status        text NOT NULL CHECK (status IN ('queued', 'dispatched', 'running',
                  'succeeded', 'failed', 'timed_out')),
  error_code    text,
  error_message text,
  result        jsonb,
  sealed_result bytea,                   -- reveal only; removed on first read or after 60 s
  progress      jsonb NOT NULL DEFAULT '[]',   -- [{"at": ..., "message": ...}], newest last, max 50
  requested_by  uuid REFERENCES users(id),
  dispatched_by text,                    -- Portal replica that sent the command
  agent_session_id text,                 -- Hello.session_id of the Agent process it was sent to (§13.8)
  deadline      timestamptz NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  dispatched_at timestamptz,
  started_at    timestamptz,
  finished_at   timestamptz
);
CREATE INDEX operations_instance_idx ON operations (instance_id, created_at DESC);
CREATE INDEX operations_queued_idx ON operations (cluster_id, created_at) WHERE status = 'queued';
-- At most one mutating operation in flight per instance.
CREATE UNIQUE INDEX operations_one_mutating_per_instance ON operations (instance_id)
  WHERE status IN ('queued', 'dispatched', 'running')
    AND kind IN ('restart', 'flush', 'rotate_credentials');

-- Observed-state plane ---------------------------------------------------
CREATE TABLE metric_samples (
  instance_id                  uuid NOT NULL,
  at                           timestamptz NOT NULL,
  reachable                    boolean NOT NULL,
  used_memory_bytes            bigint,
  max_memory_bytes             bigint,
  rss_bytes                    bigint,
  connected_clients            integer,
  blocked_clients              integer,
  ops_per_sec                  double precision,
  hit_rate                     double precision,
  keys                         bigint,
  evicted_keys_per_sec         double precision,
  expired_keys_per_sec         double precision,
  net_input_bytes_per_sec      double precision,
  net_output_bytes_per_sec     double precision,
  cpu_cores_used               double precision,
  max_replication_lag_bytes    bigint,
  connected_replicas           integer,
  rejected_connections_per_sec double precision,
  mem_fragmentation_ratio      double precision,
  PRIMARY KEY (instance_id, at)
) PARTITION BY RANGE (at);
-- Daily partitions named metric_samples_YYYYMMDD are created and dropped by a job (§13.9).

-- Audit ------------------------------------------------------------------
CREATE TABLE audit_log (
  id          uuid PRIMARY KEY,
  at          timestamptz NOT NULL DEFAULT now(),
  actor_id    uuid REFERENCES users(id),
  actor_email text NOT NULL,             -- 'system' for automatic actions
  action      text NOT NULL,             -- e.g. instance.create, operation.flush, credentials.reveal
  target_type text NOT NULL,             -- instance | change_request | operation | team | cluster | ...
  target_id   uuid,
  target_name text NOT NULL DEFAULT '',
  instance_id uuid,
  team_id     uuid,
  cluster_id  uuid,
  outcome     text NOT NULL CHECK (outcome IN ('success', 'denied', 'error')),
  details     jsonb NOT NULL DEFAULT '{}',   -- never contains secret values
  request_id  text,
  source_ip   inet,
  user_agent  text
);
CREATE INDEX audit_log_at_idx ON audit_log (at DESC);
CREATE INDEX audit_log_instance_idx ON audit_log (instance_id, at DESC) WHERE instance_id IS NOT NULL;
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, at DESC);
