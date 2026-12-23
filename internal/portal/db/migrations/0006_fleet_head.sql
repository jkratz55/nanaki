-- +goose Up

-- The head of the target branch when the indexer last saw it. It is ahead of indexed_commit
-- while something is not indexed yet.
ALTER TABLE git_state ADD COLUMN head text;
