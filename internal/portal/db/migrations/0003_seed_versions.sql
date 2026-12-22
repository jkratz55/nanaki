-- The engine versions offered from the first day (SPEC §13.5). Administrators can
-- add, deprecate and disable versions afterwards.

-- +goose Up
INSERT INTO versions (id, engine, version, image, status, is_default, license_note, counts_toward_vcpu_limit) VALUES
  (gen_random_uuid(), 'redis', '8.12.2', 'public.ecr.aws/docker/library/redis:8.12.2-alpine', 'active', true,
   'Redis 8 is licensed under RSALv2, SSPLv1 or AGPLv3.', false),
  (gen_random_uuid(), 'redis', '8.10.5', 'public.ecr.aws/docker/library/redis:8.10.5-alpine', 'active', false,
   'Redis 8 is licensed under RSALv2, SSPLv1 or AGPLv3.', false),
  (gen_random_uuid(), 'dragonfly', '2.2.1', 'docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1', 'active', true,
   'Free in production up to 100 vCPUs in aggregate.', true);
