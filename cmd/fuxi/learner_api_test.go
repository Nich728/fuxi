package main

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Nich728/fuxi/internal/dictionary"
	"github.com/Nich728/fuxi/internal/learner"
	"github.com/Nich728/fuxi/internal/platform/config"
)

// TestLearnerLevel covers the learner level (SYSTEM_DESIGN §9.6, §9.7; PRD
// V6, V8, FR-V-5, FR-V-7, FR-V-8): a level set by hand, Knowledge() and its
// rules in priority order, a failed review un-knowing a word, and the nightly
// recompute blending the hand-set level with real evidence.
func TestLearnerLevel(t *testing.T) {
	a := newTestAPI(t)
	ctx := context.Background()
	const me = "me@example.com"
	level := func(id int64, hsk int) {
		t.Helper()
		if _, err := a.pool.Exec(ctx, `UPDATE dict_entries SET hsk_level = $2 WHERE id = $1`, id, hsk); err != nil {
			t.Fatal(err)
		}
	}
	ai := a.addEntry("爱", "ai4", "ài", "to love")
	ba := a.addEntry("八", "ba1", "bā", "eight")
	mao := a.addEntry("猫", "mao1", "māo", "cat")
	cidian := a.addEntry("词典", "ci2 dian3", "cídiǎn", "dictionary")
	level(ai, 1)
	level(ba, 1)
	level(mao, 2)
	level(cidian, 3)
	device := newID()
	a.must(200, me, "PUT", "/v1/devices/"+device, map[string]any{"name": "Pixel"})
	svc := learner.NewService(a.pool, a.clock, learnerCards{a.study()}, dictionary.NewService(a.pool))
	var user uuid.UUID
	if err := a.pool.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, me).Scan(&user); err != nil {
		t.Fatal(err)
	}
	status := func(id int64) learner.WordStatus {
		t.Helper()
		ks, err := svc.Knowledge(ctx, user, []int64{id})
		if err != nil {
			t.Fatal(err)
		}
		return ks[id]
	}

	// No level yet: no profile, and nothing is assumed known.
	if p := a.must(200, me, "GET", "/v1/learner/profile", nil); p["profile"] != nil {
		t.Fatalf("profile before any level = %v", p)
	}
	if s := status(ai); s != (learner.WordStatus{Status: "unknown", Reason: "none"}) {
		t.Fatalf("爱 before a level = %v", s)
	}

	// Set by hand: HSK 1 and 2 are taken as mostly known, so their words are
	// assumed known; HSK 3 isn't.
	a.must(422, me, "PUT", "/v1/learner/profile/level", map[string]any{"band": 8})
	a.must(422, me, "PUT", "/v1/learner/profile/level", map[string]any{"band": 0})
	p := a.must(200, me, "PUT", "/v1/learner/profile/level", map[string]any{"band": 2})["profile"].(map[string]any)
	if p["level"] != 2.0 || p["prior_level"] != 2.0 || p["source"] != "manual" || p["vocab_estimate"] != 3.0 {
		t.Fatalf("hand-set profile = %v", p)
	}
	bands := list(p, "bands")
	if len(bands) != 7 || bands[1]["assumed_known"] != true || bands[2]["assumed_known"] != false || bands[0]["estimate"] != 0.9 {
		t.Fatalf("bands = %v", bands)
	}
	if s := status(ai); s != (learner.WordStatus{Status: "known", Reason: "assumed"}) {
		t.Fatalf("爱 at level 2 = %v", s)
	}
	if s := status(cidian); s.Status != "unknown" {
		t.Fatalf("词典 at level 2 = %v", s)
	}

	// A word_knowledge row beats the assumption.
	a.must(200, me, "PUT", "/v1/knowledge/"+itoa(mao), map[string]any{"status": "known"})
	if s := status(mao); s != (learner.WordStatus{Status: "known", Reason: "manual"}) {
		t.Fatalf("猫 marked known = %v", s)
	}

	// A reviewed recognition card beats everything: learning until it's stable.
	deck := newID()
	a.must(200, me, "POST", "/v1/decks", map[string]any{"id": deck, "name": "Words"})
	review := func(entry int64, rating int) {
		t.Helper()
		n := a.must(200, me, "POST", "/v1/decks/"+deck+"/notes", map[string]any{"id": newID(), "entry_id": entry})
		a.must(200, me, "POST", "/v1/reviews", map[string]any{
			"id": newID(), "card_id": list(n, "cards")[0]["id"], "rating": rating, "device_id": device,
			"reviewed_at": a.clock.Now().Format(time.RFC3339Nano),
		})
	}
	review(cidian, 3)
	if s := status(cidian); s != (learner.WordStatus{Status: "learning", Reason: "card"}) {
		t.Fatalf("词典 just reviewed = %v", s)
	}
	if _, err := a.pool.Exec(ctx, `UPDATE card_states SET stability = 30 WHERE user_id = $1`, user); err != nil {
		t.Fatal(err)
	}
	if s := status(cidian); s != (learner.WordStatus{Status: "known", Reason: "card"}) {
		t.Fatalf("词典 with a stable card = %v", s)
	}

	// Failing a word marked known: it stops counting as known (FR-V-7).
	review(mao, 1)
	ks := list(a.must(200, me, "GET", "/v1/knowledge?entry_ids="+itoa(mao), nil), "knowledge")
	if len(ks) != 1 || ks[0]["status"] != "learning" || ks[0]["source"] != "review" {
		t.Fatalf("猫 after Again = %v", ks)
	}
	if s := status(mao); s != (learner.WordStatus{Status: "learning", Reason: "card"}) {
		t.Fatalf("猫 after Again = %v", s)
	}

	// A card still being learned says nothing about its band: 爱 (HSK 1),
	// reviewed once, must not pull HSK 1 below the hand-set 0.9.
	review(ai, 3)

	// The nightly recompute blends the hand-set level (worth 10 words a band)
	// with the evidence: 猫 (HSK 2) failed, 词典 (HSK 3) known.
	// HSK 1: 0.9; HSK 2: (0 + 10 × 0.9) / 11 = 0.82; HSK 3: (1 + 0) / 11 = 0.09.
	a.clock.Advance(24 * time.Hour)
	if n, err := a.learnerTick(); n != 1 || err != nil {
		t.Fatalf("tick: %d users, err %v", n, err)
	}
	if n, err := a.learnerTick(); n != 1 || err != nil { // same day: deduplicated
		t.Fatalf("second tick: %d users, err %v", n, err)
	}
	if ran, err := a.worker().RunOnce(ctx); !ran || err != nil {
		t.Fatalf("worker ran=%v err=%v", ran, err)
	}
	if ran, _ := a.worker().RunOnce(ctx); ran {
		t.Fatal("a second recompute job was queued for the same day")
	}
	p = a.must(200, me, "GET", "/v1/learner/profile", nil)["profile"].(map[string]any)
	bands = list(p, "bands")
	if p["source"] != "recomputed" || p["level"] != 2.1 || p["prior_level"] != 2.0 ||
		bands[0]["estimate"] != 0.9 || bands[1]["estimate"] != 0.82 || bands[2]["estimate"] != 0.09 ||
		bands[1]["assumed_known"] != false {
		t.Fatalf("recomputed profile = %v", p)
	}
	// HSK 1 is still assumed known.
	if s := status(ba); s.Reason != "assumed" {
		t.Fatalf("八 after recompute = %v", s)
	}
}

// learnerTick runs one tick of the learner scheduler.
func (a *testAPI) learnerTick() (int, error) {
	_, _, lrn := newWorker(a.pool, a.clock, a.log, config.Push{}, nil)
	return lrn.Tick(context.Background())
}
