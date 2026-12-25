-- +goose Up

-- What has the namespace and the name of a managed instance in the cluster, but does not
-- belong to it, as the Agent reports it. Like "observed", it is protojson of agentpb.Instance.
ALTER TABLE instances ADD COLUMN foreign_observed jsonb;
