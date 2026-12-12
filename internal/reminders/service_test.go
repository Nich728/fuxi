package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nich728/fuxi/internal/jobs"
	"github.com/Nich728/fuxi/internal/platform/clock"
	"github.com/Nich728/fuxi/internal/platform/principal"
	"github.com/Nich728/fuxi/internal/platform/testdb"
)

func TestDueDate(t *testing.T) {
	jkt := "Asia/Jakarta" // UTC+7, no daylight saving
	at := func(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, time.FixedZone("WIB", 7*3600)) }
	cases := []struct {
		name     string
		now      time.Time
		remindAt int
		date     string
		due      bool
	}{
		{"a minute early", at(19, 59), 20 * 60, "", false},
		{"on time", at(20, 0), 20 * 60, "2026-12-12", true},
		{"late, inside the window", at(21, 30), 20 * 60, "2026-12-12", true},
		{"past the window", at(22, 0), 20 * 60, "", false},
		// A 23:30 reminder is still sent at 00:15, for the evening before.
		{"window across midnight", at(24, 15), 23*60 + 30, "2026-12-12", true},
		{"morning reminder", at(7, 5), 7 * 60, "2026-12-12", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			date, due, err := dueDate(c.now, jkt, c.remindAt)
			if err != nil {
				t.Fatal(err)
			}
			if due != c.due || date != c.date {
				t.Errorf("dueDate = %q, %v; want %q, %v", date, due, c.date, c.due)
			}
		})
	}
	if _, _, err := dueDate(at(20, 0), "Not/AZone", 0); err == nil {
		t.Error("an unknown time zone should fail")
	}
}

func TestReminderMessage(t *testing.T) {
	cases := []struct {
		today       Today
		send        bool
		title, body string
	}{
		{Today{Due: 13, New: 20}, true, "33 cards due today", "13 reviews and 20 new words, about 9 minutes."},
		{Today{Due: 1}, true, "1 card due today", "1 review, about 1 minute."},
		{Today{New: 5}, true, "5 cards due today", "5 new words, about 2 minutes."},
		// Studied already, reviews left: say what's left.
		{Today{Due: 12, New: 10, ReviewedToday: 30}, true, "12 reviews left today", "About 2 minutes to finish."},
		// Studied already and only new words remain: done for the day.
		{Today{New: 10, ReviewedToday: 30}, false, "", ""},
		{Today{}, false, "", ""},
	}
	for _, c := range cases {
		m, ok := ReminderMessage(c.today)
		if ok != c.send || m.Title != c.title || m.Body != c.body {
			t.Errorf("ReminderMessage(%+v) = %q / %q, %v; want %q / %q, %v", c.today, m.Title, m.Body, ok, c.title, c.body, c.send)
		}
		if ok && (m.URL != "/review" || m.Tag != "fuxi-reminder") {
			t.Errorf("message %+v should open the review and replace older reminders", m)
		}
	}
}

func TestParseTime(t *testing.T) {
	for in, want := range map[string]int{"00:00": 0, "07:30": 450, "20:00": 1200, "23:59": 1439} {
		got, err := ParseTime(in)
		if err != nil || got != want {
			t.Errorf("ParseTime(%q) = %d, %v; want %d", in, got, err, want)
		}
		if FormatTime(got) != in {
			t.Errorf("FormatTime(%d) = %q, want %q", got, FormatTime(got), in)
		}
	}
	for _, bad := range []string{"", "24:00", "8pm", "20:60", "20"} {
		if _, err := ParseTime(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("ParseTime(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}

// Fakes for the integration tests.

type fakeUsers map[uuid.UUID]principal.Principal

func (f fakeUsers) Principal(_ context.Context, id uuid.UUID) (principal.Principal, error) {
	return f[id], nil
}

type fakeStudy struct{ today Today }

func (f *fakeStudy) Today(context.Context, principal.Principal) (Today, error) { return f.today, nil }

type sent struct {
	to Target
	m  Message
}

type fakeSender struct {
	mu   sync.Mutex
	sent []sent
	err  error
}

func (f *fakeSender) Send(_ context.Context, to Target, m Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, sent{to, m})
	return nil
}

type env struct {
	pool   *pgxpool.Pool
	clock  *clock.Fake
	svc    *Service
	study  *fakeStudy
	sender *fakeSender
	user   uuid.UUID
	worker *jobs.Worker
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.Start(t, true)
	// 19:00 in Jakarta.
	clk := clock.NewFake(time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC))
	user := uuid.Must(uuid.NewV7())
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO users (id, email, created_at, last_seen_at) VALUES ($1, 'me@example.com', now(), now())`, user); err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, clock: clk, user: user, study: &fakeStudy{}, sender: &fakeSender{}}
	users := fakeUsers{user: {UserID: user, Timezone: "Asia/Jakarta", DayStartsAt: 4}}
	e.svc = NewService(pool, clk, users, e.study, e.sender, "BPublicKey")
	e.worker = jobs.NewWorker(pool, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]jobs.Handler{JobSend: e.svc.SendJob})
	return e
}

func input(endpoint, at string) Input {
	var in Input
	in.Endpoint = endpoint
	in.Keys.P256dh = "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM"
	in.Keys.Auth = "tBHItJI5svbpez7KI4CCXg"
	in.RemindAt = at
	return in
}

// runJobs runs queued jobs until none are ready and returns their results.
func (e *env) runJobs(t *testing.T) []SendResult {
	t.Helper()
	var out []SendResult
	for {
		ran, err := e.worker.RunOnce(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !ran {
			break
		}
	}
	rows, err := e.pool.Query(context.Background(), `SELECT result FROM jobs WHERE status = 'succeeded' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		var r SendResult
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(b, &r)
		out = append(out, r)
	}
	return out
}

func TestSaveSubscription(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id := uuid.Must(uuid.NewV7())

	sub, err := e.svc.Save(ctx, e.user, id, input("https://push.example.com/a", "20:00"))
	if err != nil {
		t.Fatal(err)
	}
	if sub.RemindAt != "20:00" {
		t.Errorf("remind_at = %q", sub.RemindAt)
	}
	// Saving again changes the time; it's the same row.
	if sub, err = e.svc.Save(ctx, e.user, id, input("https://push.example.com/a", "07:30")); err != nil || sub.RemindAt != "07:30" {
		t.Fatalf("resave = %+v, %v", sub, err)
	}
	// The same browser under a new id replaces the old row.
	id2 := uuid.Must(uuid.NewV7())
	if _, err := e.svc.Save(ctx, e.user, id2, input("https://push.example.com/a", "21:00")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(ctx, e.user, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("old row still there: %v", err)
	}

	for name, in := range map[string]Input{
		"http endpoint": input("http://push.example.com/a", "20:00"),
		"bad time":      input("https://push.example.com/a", "25:00"),
		"no keys":       {Endpoint: "https://push.example.com/a", RemindAt: "20:00"},
	} {
		if _, err := e.svc.Save(ctx, e.user, uuid.Must(uuid.NewV7()), in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}

	if err := e.svc.Delete(ctx, e.user, id2); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx, e.user, id2); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete = %v", err)
	}
}

func TestDailyReminder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	id := uuid.Must(uuid.NewV7())
	if _, err := e.svc.Save(ctx, e.user, id, input("https://push.example.com/a", "20:00")); err != nil {
		t.Fatal(err)
	}
	e.study.today = Today{Due: 13, New: 20}

	// 19:00: not yet.
	if n, err := e.svc.Tick(ctx); err != nil || n != 0 {
		t.Fatalf("tick at 19:00 = %d, %v", n, err)
	}
	// 20:01: one job, and ticking again the same evening adds none.
	e.clock.Advance(61 * time.Minute)
	for range 3 {
		if _, err := e.svc.Tick(ctx); err != nil {
			t.Fatal(err)
		}
		e.clock.Advance(time.Minute)
	}
	results := e.runJobs(t)
	if len(results) != 1 || !results[0].Sent {
		t.Fatalf("results = %+v, want one sent", results)
	}
	if len(e.sender.sent) != 1 || e.sender.sent[0].m.Title != "33 cards due today" ||
		e.sender.sent[0].to.Endpoint != "https://push.example.com/a" {
		t.Fatalf("sent = %+v", e.sender.sent)
	}
	if sub, _ := e.svc.Get(ctx, e.user, id); sub.LastSentAt == nil {
		t.Error("last_sent_at not set")
	}

	// The next evening, with nothing due: the job runs but sends nothing.
	e.study.today = Today{}
	e.clock.Advance(24 * time.Hour)
	if n, err := e.svc.Tick(ctx); err != nil || n != 1 {
		t.Fatalf("next day tick = %d, %v", n, err)
	}
	if results = e.runJobs(t); results[len(results)-1].Reason != "nothing due" || len(e.sender.sent) != 1 {
		t.Errorf("nothing due: results = %+v, sent %d", results, len(e.sender.sent))
	}

	// The day after, the browser has unsubscribed: the row is removed.
	e.study.today = Today{Due: 3}
	e.sender.err = ErrGone
	e.clock.Advance(24 * time.Hour)
	if _, err := e.svc.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if results = e.runJobs(t); results[len(results)-1].Reason != "subscription gone" {
		t.Errorf("gone: results = %+v", results)
	}
	if _, err := e.svc.Get(ctx, e.user, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("gone subscription still saved: %v", err)
	}
}

func TestDisabled(t *testing.T) {
	pool := testdb.Start(t, true)
	svc := NewService(pool, clock.NewFake(time.Now()), fakeUsers{}, &fakeStudy{}, nil, "")
	if _, err := svc.PublicKey(); !errors.Is(err, ErrDisabled) {
		t.Errorf("PublicKey = %v", err)
	}
	if _, err := svc.Save(context.Background(), uuid.New(), uuid.New(), input("https://push.example.com/a", "20:00")); !errors.Is(err, ErrDisabled) {
		t.Errorf("Save = %v", err)
	}
	if n, err := svc.Tick(context.Background()); n != 0 || err != nil {
		t.Errorf("Tick = %d, %v", n, err)
	}
}
