-- +goose Up

-- Where the Agent is connected from. If another one takes over the connection, the audit log
-- says where both were, because the token may have been stolen.
ALTER TABLE clusters ADD COLUMN connected_from inet;
