-- +goose Up
-- Every 15 seconds a job looks for passwords that nobody has fetched. There is hardly ever
-- one, among all operations of all time.
CREATE INDEX operations_sealed_idx ON operations (finished_at) WHERE sealed_result IS NOT NULL;
