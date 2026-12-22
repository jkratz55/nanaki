-- Advisory locks that belong to a connection. The 64-bit hash keeps names from
-- colliding, which the 32-bit hashtext would do far too easily.

-- name: WaitForAdvisoryLock :exec
SELECT pg_advisory_lock(hashtextextended('nanaki:' || @name::text, 0));

-- name: TryAdvisoryLock :one
SELECT pg_try_advisory_lock(hashtextextended('nanaki:' || @name::text, 0));

-- name: ReleaseAdvisoryLock :one
SELECT pg_advisory_unlock(hashtextextended('nanaki:' || @name::text, 0));
