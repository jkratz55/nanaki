-- +goose Up

-- session_id names an Agent process, which keeps it when it connects again. So it cannot
-- tell a connection from the one before, which the Portal may not know to be dead yet.
ALTER TABLE clusters ADD COLUMN connection_id uuid;
