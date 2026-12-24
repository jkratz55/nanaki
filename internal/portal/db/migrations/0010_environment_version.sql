-- +goose Up

-- Counts the changes of an environment, so that a form that was open during another change
-- cannot undo it.
ALTER TABLE environments ADD COLUMN version bigint NOT NULL DEFAULT 1;
