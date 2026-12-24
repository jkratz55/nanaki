-- +goose Up

-- Two jobs look for operations that are not finished, every few seconds. There are few of
-- them among all that are kept as a history.
CREATE INDEX operations_open_idx ON operations (deadline) WHERE status IN ('queued', 'dispatched', 'running');
