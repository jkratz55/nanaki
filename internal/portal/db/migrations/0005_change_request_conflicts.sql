-- +goose Up

-- How often the pull request had to be opened again because something else was merged first.
-- attempts counts failures in a row instead, of which there may be any number.
ALTER TABLE change_requests ADD COLUMN conflicts integer NOT NULL DEFAULT 0;
