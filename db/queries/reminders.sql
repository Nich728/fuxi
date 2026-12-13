-- Queries owned by internal/reminders (SYSTEM_DESIGN §4.8). Every query is
-- scoped to a user except ListReminderTimes, the scheduler's scan (§11.1).

-- name: UpsertSubscription :one
-- Saves a device's subscription. An id owned by another user matches no
-- row, so nothing is returned.
INSERT INTO push_subscriptions (id, user_id, endpoint, p256dh, auth, remind_at, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(endpoint), sqlc.arg(p256dh), sqlc.arg(auth),
        sqlc.arg(remind_at), sqlc.arg(now), sqlc.arg(now))
ON CONFLICT (id) DO UPDATE
SET endpoint = EXCLUDED.endpoint, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth,
    remind_at = EXCLUDED.remind_at, updated_at = EXCLUDED.updated_at
WHERE push_subscriptions.user_id = EXCLUDED.user_id
RETURNING *;

-- name: DeleteOtherSubscriptionsForEndpoint :exec
-- A browser that subscribes again under a new id replaces its old row.
DELETE FROM push_subscriptions
WHERE user_id = sqlc.arg(user_id) AND endpoint = sqlc.arg(endpoint) AND id <> sqlc.arg(id);

-- name: GetSubscription :one
SELECT * FROM push_subscriptions WHERE id = $1 AND user_id = $2;

-- name: DeleteSubscription :execrows
DELETE FROM push_subscriptions WHERE id = $1 AND user_id = $2;

-- name: MarkSent :exec
UPDATE push_subscriptions SET last_sent_at = sqlc.arg(now)::timestamptz
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id);

-- name: ListReminderTimes :many
-- The scheduler's scan: which device wants a reminder at what time. It
-- reads no keys or endpoints; the send job loads those scoped to the user.
SELECT id, user_id, remind_at FROM push_subscriptions ORDER BY user_id, id;
