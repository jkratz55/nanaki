-- name: Notify :exec
-- In a transaction, the notification is sent when the transaction commits.
SELECT pg_notify(@channel::text, @payload::text);
