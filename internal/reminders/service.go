// Package reminders sends the daily review reminder as a Web Push
// notification (SYSTEM_DESIGN §11.1, ADR-0022, PRD R12).
//
// A browser that turns reminders on saves a push subscription with the local
// time it wants to be reminded. Once a minute the worker's scheduler looks
// for devices whose time has come and enqueues one send job per device and
// day; the job checks the user's study summary and sends only when there is
// something to review.
package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Nich728/fuxi/internal/jobs"
	"github.com/Nich728/fuxi/internal/platform/clock"
	"github.com/Nich728/fuxi/internal/platform/principal"
	"github.com/Nich728/fuxi/internal/reminders/remindersdb"
)

var (
	// ErrNotFound is returned for a subscription that doesn't exist or isn't the user's.
	ErrNotFound = errors.New("subscription not found")
	// ErrInvalid wraps a validation failure.
	ErrInvalid = errors.New("invalid subscription")
	// ErrDisabled is returned when the server has no VAPID keys.
	ErrDisabled = errors.New("reminders are not set up on this server")
	// ErrGone is returned by a Sender when the push service says the
	// subscription no longer exists (HTTP 404 or 410).
	ErrGone = errors.New("push subscription is gone")
)

// JobSend is the job kind that sends one device's reminder for one day.
const JobSend = "reminders.send"

// Window is how long after a device's reminder time the scheduler still
// sends that day's reminder, so a worker restart doesn't skip a day but a
// reminder never arrives hours late.
const Window = 2 * time.Hour

// Users gives the user's timezone and study-day start (internal/identity).
type Users interface {
	Principal(ctx context.Context, userID uuid.UUID) (principal.Principal, error)
}

// Today is what's left to study today (internal/study's summary).
type Today struct {
	Due           int64 // reviews due by the end of the study day
	New           int64 // new cards still allowed today
	ReviewedToday int64 // reviews already done this study day
}

// Study reports what's left today for a user.
type Study interface {
	Today(ctx context.Context, p principal.Principal) (Today, error)
}

// Message is a notification as the service worker shows it.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"` // opened when the notification is tapped
	Tag   string `json:"tag"` // a newer reminder replaces an older one
}

// Target is where a Sender delivers.
type Target struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// Sender delivers a message to one browser. It returns ErrGone when the
// push service no longer knows the subscription.
type Sender interface {
	Send(ctx context.Context, to Target, m Message) error
}

// Service manages subscriptions and sends reminders.
type Service struct {
	db        DB
	q         *remindersdb.Queries
	clock     clock.Clock
	users     Users
	study     Study
	sender    Sender
	publicKey string
}

// DB is a pool: the service runs its own transactions.
type DB interface {
	remindersdb.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

// NewService returns a Service. With an empty publicKey (no VAPID keys
// configured) reminders are off: saving and testing return ErrDisabled.
func NewService(db DB, clk clock.Clock, users Users, study Study, sender Sender, publicKey string) *Service {
	return &Service{
		db: db, q: remindersdb.New(db), clock: clk,
		users: users, study: study, sender: sender, publicKey: publicKey,
	}
}

// Enabled reports whether the server can send push notifications.
func (s *Service) Enabled() bool { return s.publicKey != "" && s.sender != nil }

// PublicKey is the VAPID public key browsers subscribe with (base64url).
func (s *Service) PublicKey() (string, error) {
	if !s.Enabled() {
		return "", ErrDisabled
	}
	return s.publicKey, nil
}

// Subscription is a device's reminder as the API shows it. Keys and the
// endpoint stay on the server.
type Subscription struct {
	ID         uuid.UUID  `json:"id"`
	RemindAt   string     `json:"remind_at"` // HH:MM, local time
	LastSentAt *time.Time `json:"last_sent_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Input is what a device sends to turn reminders on or change the time.
type Input struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
	RemindAt string `json:"remind_at"` // HH:MM
}

// Save creates or updates a device's subscription. Saving the same input
// again is harmless.
func (s *Service) Save(ctx context.Context, userID, id uuid.UUID, in Input) (Subscription, error) {
	if !s.Enabled() {
		return Subscription{}, ErrDisabled
	}
	minutes, err := ParseTime(in.RemindAt)
	if err != nil {
		return Subscription{}, err
	}
	if err := validEndpoint(in.Endpoint); err != nil {
		return Subscription{}, err
	}
	if !base64url(in.Keys.P256dh, 60, 120) || !base64url(in.Keys.Auth, 16, 40) {
		return Subscription{}, fmt.Errorf("%w: keys.p256dh and keys.auth must be base64url keys from PushManager", ErrInvalid)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Subscription{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	if err := q.DeleteOtherSubscriptionsForEndpoint(ctx, remindersdb.DeleteOtherSubscriptionsForEndpointParams{
		UserID: userID, Endpoint: in.Endpoint, ID: id,
	}); err != nil {
		return Subscription{}, fmt.Errorf("replace old subscription: %w", err)
	}
	row, err := q.UpsertSubscription(ctx, remindersdb.UpsertSubscriptionParams{
		ID: id, UserID: userID, Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth,
		RemindAt: int16(minutes), Now: s.clock.Now(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Subscription{}, ErrNotFound // the id is another user's
	}
	if err != nil {
		return Subscription{}, fmt.Errorf("save subscription: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Subscription{}, fmt.Errorf("commit: %w", err)
	}
	return toSubscription(row), nil
}

// Get returns the user's subscription.
func (s *Service) Get(ctx context.Context, userID, id uuid.UUID) (Subscription, error) {
	row, err := s.load(ctx, userID, id)
	if err != nil {
		return Subscription{}, err
	}
	return toSubscription(row), nil
}

// Delete turns reminders off for a device.
func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID) error {
	n, err := s.q.DeleteSubscription(ctx, remindersdb.DeleteSubscriptionParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("delete subscription: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Test sends a notification to the device now, so the user can see that
// reminders work.
func (s *Service) Test(ctx context.Context, userID, id uuid.UUID) error {
	if !s.Enabled() {
		return ErrDisabled
	}
	row, err := s.load(ctx, userID, id)
	if err != nil {
		return err
	}
	err = s.sender.Send(ctx, target(row), Message{
		Title: "Reminders are on",
		Body:  "You'll get one like this at " + FormatTime(int(row.RemindAt)) + " when cards are due.",
		URL:   "/", Tag: "fuxi-test",
	})
	if errors.Is(err, ErrGone) {
		_, _ = s.q.DeleteSubscription(ctx, remindersdb.DeleteSubscriptionParams{ID: id, UserID: userID})
		return ErrNotFound
	}
	return err
}

func (s *Service) load(ctx context.Context, userID, id uuid.UUID) (remindersdb.PushSubscription, error) {
	row, err := s.q.GetSubscription(ctx, remindersdb.GetSubscriptionParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, fmt.Errorf("load subscription: %w", err)
	}
	return row, nil
}

// Tick enqueues the send job for every device whose reminder time has come
// today (within Window). The job's dedupe key is the device and its local
// date, so ticking again the same day enqueues nothing new. It returns how
// many devices were due a reminder.
func (s *Service) Tick(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, nil
	}
	rows, err := s.q.ListReminderTimes(ctx)
	if err != nil {
		return 0, fmt.Errorf("list reminder times: %w", err)
	}
	now := s.clock.Now()
	users := map[uuid.UUID]principal.Principal{}
	n := 0
	for _, r := range rows {
		p, ok := users[r.UserID]
		if !ok {
			if p, err = s.users.Principal(ctx, r.UserID); err != nil {
				return n, fmt.Errorf("load user: %w", err)
			}
			users[r.UserID] = p
		}
		date, due, err := dueDate(now, p.Timezone, int(r.RemindAt))
		if err != nil {
			return n, err
		}
		if !due {
			continue
		}
		if _, err := jobs.Enqueue(ctx, s.db, s.clock, jobs.New{
			Kind: JobSend, UserID: r.UserID,
			Payload:     sendPayload{SubscriptionID: r.ID, Date: date},
			DedupeKey:   JobSend + ":" + r.ID.String() + ":" + date,
			MaxAttempts: 3,
		}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// dueDate reports whether now is within Window after remindAt (minutes after
// local midnight in tz), and the local date of that reminder.
func dueDate(now time.Time, tz string, remindAt int) (string, bool, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return "", false, fmt.Errorf("load time zone %q: %w", tz, err)
	}
	local := now.In(loc)
	// Today's reminder, or yesterday's if it was late in the evening and the
	// window runs past midnight.
	for _, back := range []int{0, 1} {
		day := local.AddDate(0, 0, -back)
		at := time.Date(day.Year(), day.Month(), day.Day(), remindAt/60, remindAt%60, 0, 0, loc)
		if !now.Before(at) && now.Before(at.Add(Window)) {
			return at.Format(time.DateOnly), true, nil
		}
	}
	return "", false, nil
}

type sendPayload struct {
	SubscriptionID uuid.UUID `json:"subscription_id"`
	Date           string    `json:"date"` // the device's local date of the reminder
}

// SendResult is the job's stored result.
type SendResult struct {
	Sent   bool   `json:"sent"`
	Reason string `json:"reason,omitempty"` // why nothing was sent
}

// SendJob sends one device's reminder (job kind JobSend). It is idempotent:
// a device already reminded that day is skipped.
func (s *Service) SendJob(ctx context.Context, j jobs.Job) (any, error) {
	if !s.Enabled() {
		return SendResult{Reason: "disabled"}, nil
	}
	var pl sendPayload
	if err := json.Unmarshal(j.Payload, &pl); err != nil {
		return nil, jobs.Permanent(fmt.Errorf("decode payload: %w", err))
	}
	row, err := s.load(ctx, j.UserID, pl.SubscriptionID)
	if errors.Is(err, ErrNotFound) {
		return SendResult{Reason: "turned off"}, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := s.users.Principal(ctx, j.UserID)
	if err != nil {
		return nil, fmt.Errorf("load user: %w", err)
	}
	if row.LastSentAt != nil {
		if loc, err := time.LoadLocation(p.Timezone); err == nil && row.LastSentAt.In(loc).Format(time.DateOnly) == pl.Date {
			return SendResult{Reason: "already sent"}, nil
		}
	}
	today, err := s.study.Today(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("load study summary: %w", err)
	}
	m, ok := ReminderMessage(today)
	if !ok {
		return SendResult{Reason: "nothing due"}, nil
	}
	err = s.sender.Send(ctx, target(row), m)
	if errors.Is(err, ErrGone) {
		// The browser unsubscribed or was reset: stop trying it.
		if _, delErr := s.q.DeleteSubscription(ctx, remindersdb.DeleteSubscriptionParams{ID: row.ID, UserID: j.UserID}); delErr != nil {
			return nil, fmt.Errorf("delete gone subscription: %w", delErr)
		}
		return SendResult{Reason: "subscription gone"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("send: %w", err)
	}
	if err := s.q.MarkSent(ctx, remindersdb.MarkSentParams{ID: row.ID, UserID: j.UserID, Now: s.clock.Now()}); err != nil {
		return nil, fmt.Errorf("mark sent: %w", err)
	}
	return SendResult{Sent: true}, nil
}

// ReminderMessage is the day's reminder, or false when there's nothing to
// remind about: no reviews due and either no new words left or the user has
// already studied today.
func ReminderMessage(t Today) (Message, bool) {
	m := Message{URL: "/review", Tag: "fuxi-reminder"}
	switch {
	case t.Due > 0 && t.ReviewedToday > 0:
		m.Title = plural(t.Due, "review", "reviews") + " left today"
		m.Body = "About " + plural(minutes(t.Due, 0), "minute", "minutes") + " to finish."
	case t.Due > 0 || (t.New > 0 && t.ReviewedToday == 0):
		fresh := t.New
		if t.ReviewedToday > 0 {
			fresh = 0
		}
		m.Title = plural(t.Due+fresh, "card", "cards") + " due today"
		var parts []string
		if t.Due > 0 {
			parts = append(parts, plural(t.Due, "review", "reviews"))
		}
		if fresh > 0 {
			parts = append(parts, plural(fresh, "new word", "new words"))
		}
		m.Body = strings.Join(parts, " and ") + ", about " + plural(minutes(t.Due, fresh), "minute", "minutes") + "."
	default:
		return Message{}, false
	}
	return m, true
}

// minutes matches the home screen's estimate (web/src/lib/format.ts
// sessionMinutes): about 8 seconds a review and 20 a new word.
func minutes(due, fresh int64) int64 {
	return max(1, (due*8+fresh*20+59)/60)
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.FormatInt(n, 10) + " " + many
}

// ParseTime reads "HH:MM" as minutes after midnight.
func ParseTime(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("%w: remind_at must be a time like 20:00", ErrInvalid)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// FormatTime writes minutes after midnight as "HH:MM".
func FormatTime(m int) string {
	return fmt.Sprintf("%02d:%02d", m/60, m%60)
}

func validEndpoint(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(s) > 2048 {
		return fmt.Errorf("%w: endpoint must be the https URL from PushManager", ErrInvalid)
	}
	return nil
}

// base64url checks a key's alphabet and length (padding allowed).
func base64url(s string, minLen, maxLen int) bool {
	s = strings.TrimRight(s, "=")
	if len(s) < minLen || len(s) > maxLen {
		return false
	}
	for _, c := range s {
		ok := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func target(r remindersdb.PushSubscription) Target {
	return Target{Endpoint: r.Endpoint, P256dh: r.P256dh, Auth: r.Auth}
}

func toSubscription(r remindersdb.PushSubscription) Subscription {
	return Subscription{ID: r.ID, RemindAt: FormatTime(int(r.RemindAt)), LastSentAt: r.LastSentAt, CreatedAt: r.CreatedAt}
}
