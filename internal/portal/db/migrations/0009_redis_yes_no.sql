-- +goose Up

-- Redis wants "yes" or "no" where the type bool gives "true" or "false", and does not start
-- with those. Only Dragonfly understands them.
UPDATE config_keys SET value_type = 'enum', enum_values = '{yes,no}', updated_at = now()
  WHERE engine = 'redis' AND value_type = 'bool';
ALTER TABLE config_keys ADD CONSTRAINT config_keys_redis_bool CHECK (engine <> 'redis' OR value_type <> 'bool');
