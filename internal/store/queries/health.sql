-- name: Ping :one
-- Used by /readyz to check that queries work end to end.
SELECT 1::int AS ok;
