-- name: InsertMetricSamples :execrows
-- Each element of samples has the columns of metric_samples, but the namespace, name and
-- uid of the instance instead of its ID. Samples of an instance that the cluster no longer
-- has are left out, also if there is a new one of the same name.
INSERT INTO metric_samples (instance_id, at, reachable, used_memory_bytes, max_memory_bytes, rss_bytes, connected_clients,
  blocked_clients, ops_per_sec, hit_rate, keys, evicted_keys_per_sec, expired_keys_per_sec, net_input_bytes_per_sec,
  net_output_bytes_per_sec, cpu_cores_used, max_replication_lag_bytes, connected_replicas, rejected_connections_per_sec,
  mem_fragmentation_ratio)
SELECT instances.id, s.at, s.reachable, s.used_memory_bytes, s.max_memory_bytes, s.rss_bytes, s.connected_clients,
  s.blocked_clients, s.ops_per_sec, s.hit_rate, s.keys, s.evicted_keys_per_sec, s.expired_keys_per_sec, s.net_input_bytes_per_sec,
  s.net_output_bytes_per_sec, s.cpu_cores_used, s.max_replication_lag_bytes, s.connected_replicas, s.rejected_connections_per_sec,
  s.mem_fragmentation_ratio
FROM jsonb_to_recordset(@samples::jsonb) AS s(namespace text, name text, uid text, at timestamptz, reachable boolean,
    used_memory_bytes bigint, max_memory_bytes bigint, rss_bytes bigint, connected_clients integer, blocked_clients integer,
    ops_per_sec double precision, hit_rate double precision, keys bigint, evicted_keys_per_sec double precision,
    expired_keys_per_sec double precision, net_input_bytes_per_sec double precision, net_output_bytes_per_sec double precision,
    cpu_cores_used double precision, max_replication_lag_bytes bigint, connected_replicas integer,
    rejected_connections_per_sec double precision, mem_fragmentation_ratio double precision)
  JOIN instances ON instances.cluster_id = @cluster_id AND instances.namespace = s.namespace AND instances.name = s.name
    AND instances.observed_uid = s.uid AND instances.status NOT IN ('deleted', 'rejected')
ON CONFLICT (instance_id, at) DO NOTHING;

-- name: ReadMetricBuckets :many
-- The samples of an instance from starts_at until before ends_at, in buckets of so many
-- seconds that begin at starts_at. There is a row for every bucket, which is NULL if there
-- are no samples. It is JSON, because sqlc takes the result of avg for never NULL.
WITH span AS (
  SELECT @starts_at::timestamptz AS starts_at, @ends_at::timestamptz AS ends_at,
    make_interval(secs => @step_seconds::float8) AS step
)
SELECT to_jsonb(buckets) AS bucket
FROM span
  CROSS JOIN LATERAL generate_series(span.starts_at, span.ends_at - span.step, span.step) AS starts(at)
  LEFT JOIN (
    SELECT date_bin(span.step, metric_samples.at, span.starts_at) AS at,
      avg(reachable::integer)::float8 AS reachable,
      avg(used_memory_bytes)::float8 AS used_memory_bytes,
      max(used_memory_bytes)::float8 AS used_memory_bytes_max,
      avg(max_memory_bytes)::float8 AS max_memory_bytes,
      avg(rss_bytes)::float8 AS rss_bytes,
      avg(connected_clients)::float8 AS connected_clients,
      max(connected_clients)::float8 AS connected_clients_max,
      avg(blocked_clients)::float8 AS blocked_clients,
      avg(ops_per_sec)::float8 AS ops_per_sec,
      avg(hit_rate)::float8 AS hit_rate,
      avg(keys)::float8 AS keys,
      avg(evicted_keys_per_sec)::float8 AS evicted_keys_per_sec,
      avg(expired_keys_per_sec)::float8 AS expired_keys_per_sec,
      avg(net_input_bytes_per_sec)::float8 AS net_input_bytes_per_sec,
      avg(net_output_bytes_per_sec)::float8 AS net_output_bytes_per_sec,
      avg(cpu_cores_used)::float8 AS cpu_cores_used,
      avg(max_replication_lag_bytes)::float8 AS max_replication_lag_bytes,
      max(max_replication_lag_bytes)::float8 AS max_replication_lag_bytes_max,
      avg(connected_replicas)::float8 AS connected_replicas,
      avg(rejected_connections_per_sec)::float8 AS rejected_connections_per_sec,
      avg(mem_fragmentation_ratio)::float8 AS mem_fragmentation_ratio
    FROM metric_samples CROSS JOIN span
    WHERE instance_id = @instance_id AND metric_samples.at >= span.starts_at AND metric_samples.at < span.ends_at
    GROUP BY 1
  ) AS buckets ON buckets.at = starts.at
ORDER BY starts.at;
