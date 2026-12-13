-- Daily review reminders sent as Web Push notifications (SYSTEM_DESIGN §4.8,
-- §11.1; ADR-0022). Owned by internal/reminders.
--
-- One row per browser that turned reminders on. The endpoint and keys come
-- from the browser's PushManager; remind_at is the local time of day, in the
-- user's timezone, at which that device is reminded.

-- +goose Up
CREATE TABLE push_subscriptions (
    id            uuid PRIMARY KEY,                 -- client-generated UUIDv7, kept on the device
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    endpoint      text NOT NULL,                    -- the push service URL for this browser
    p256dh        text NOT NULL,                    -- the browser's public key (base64url)
    auth          text NOT NULL,                    -- the browser's auth secret (base64url)
    remind_at     smallint NOT NULL CHECK (remind_at BETWEEN 0 AND 1439), -- minutes after local midnight
    last_sent_at  timestamptz,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    UNIQUE (user_id, endpoint)
);

-- +goose Down
DROP TABLE push_subscriptions;
