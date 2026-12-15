-- +goose Up
-- btree_gist lets the busy_blocks exclusion constraint combine
-- "same resource" (=) with "overlapping time" (&&). See PLAN.md §2 and §6.
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- +goose Down
-- Intentionally empty: extensions are shared by the whole database
-- (and by parallel test schemas), so they are never dropped here.
SELECT 1;
