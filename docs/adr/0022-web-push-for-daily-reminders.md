# ADR-0022: Web Push for the daily review reminder

| | |
|---|---|
| **Status** | Accepted |
| **Date** | 2026-12-12 |
| **Related** | SYSTEM_DESIGN §4.8, §11.1; PRD R12, FR-R-4; ADR-0002 |

## Context

Spaced repetition only works if the learner opens the app every day. The PRD listed a "Discord reminder" under Later. Fuxi is already an installable PWA, and browsers can now show notifications for one, including iPhones since iOS 16.4 (once the app is added to the Home Screen).

## Decision

**Send the reminder as a Web Push notification**, with VAPID keys (RFC 8292) and payloads encrypted for the browser (RFC 8291), through the browser's own push service.

- **Per device.** Each browser that turns reminders on saves its push subscription and a local time (default 20:00). A phone can remind at 20:00 while a laptop stays quiet.
- **Only when there's something to do.** The send job reads the same summary as the home screen. It skips the day when nothing is due, or when the learner has already studied and only new words remain.
- **Postgres schedules it (ADR-0002).** The worker ticks once a minute and enqueues one `reminders.send` job per device and local date, deduplicated by the job's `dedupe_key`. A restarted worker or a second worker can't send twice, and a reminder more than two hours late is dropped rather than sent at midnight.
- **Self-cleaning.** A push service answering 404 or 410 means the browser unsubscribed; the subscription is deleted.
- **Off without keys.** With no `FUXI_VAPID_*` settings the endpoints answer 503 and the scheduler doesn't run, so development and tests need no keys.

## Alternatives considered

- **Discord or Telegram bot.** Needs an account on another service, a bot token and a linked identity; it reminds in a chat app rather than on the app's own icon.
- **Email.** Easy to ignore and needs a mail provider; Fuxi stores the email only to identify the user.
- **A hosted push service (Firebase Cloud Messaging, OneSignal).** Adds a third-party SDK and account for something the standard does directly. Web Push already goes through each browser vendor's service.
- **Local notifications scheduled on the device.** The web has no reliable way to schedule a notification while the app is closed (the Notification Triggers proposal was abandoned), and the device can't know what's due without the server.
- **A cron job outside the app.** Another moving part to deploy; the job queue already has retries, dedupe and a dashboard in `jobs`.

## Consequences

- One new secret: the VAPID private key, kept in `deploy/production/.env`. Changing the key pair invalidates every subscription, so it's generated once (`fuxi vapid`).
- On iPhone, reminders need the app on the Home Screen; the Settings screen says so when push isn't available.
- The scheduler's scan reads every device's reminder time without a user filter, like the job claim and reaper. It reads only ids and times; endpoints and keys are loaded by the send job, scoped to the user.
- The tick loads each user's timezone through identity, one query per user with a subscription. That's fine for a handful of users; with many it would become one joined query in identity.
