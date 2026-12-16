package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestTypedRecall covers a checked answer on a recall card (PRD R8, R10,
// FR-X-3, FR-X-6; ADR-0019): the exercise is stored with the review, the
// learner's rating (not the check's suggestion) schedules the card, and
// replaying the log ignores the exercise.
func TestTypedRecall(t *testing.T) {
	a := newTestAPI(t)
	const me = "owner@example.com"
	cidian := a.addEntry("词典", "ci2 dian3", "cídiǎn", "dictionary")
	device := newID()
	a.must(200, me, "PUT", "/v1/devices/"+device, map[string]any{"name": "Pixel"})

	// Typed answers are on by default and can be turned off per deck.
	deck := newID()
	d := a.must(200, me, "POST", "/v1/decks", map[string]any{"id": deck, "name": "Words"})
	if d["settings"].(map[string]any)["type_answers"] != true {
		t.Fatalf("new deck settings = %v", d["settings"])
	}
	if d := a.must(200, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{"type_answers": false}}); d["settings"].(map[string]any)["type_answers"] != false {
		t.Fatalf("patched settings = %v", d["settings"])
	}

	note := newID()
	n := a.must(200, me, "POST", "/v1/decks/"+deck+"/notes", map[string]any{"id": note, "entry_id": cidian})
	recognition, recall := list(n, "cards")[0]["id"].(string), list(n, "cards")[1]["id"].(string)

	// A wrong typed answer suggests Again; the learner overrules it with Hard.
	review := map[string]any{
		"id": newID(), "card_id": recall, "rating": 2, "device_id": device,
		"reviewed_at": a.clock.Now().Format(time.RFC3339Nano), "duration_ms": 6100,
		"exercise": map[string]any{"kind": "recall", "answer": "ci2 tian3", "correct": false, "suggested_rating": 1, "checker": "app"},
	}
	r := a.must(200, me, "POST", "/v1/reviews", review)
	if r["card"].(map[string]any)["state"] != "learning" {
		t.Fatalf("review = %v", r)
	}
	var stored []byte
	var rating int
	if err := a.pool.QueryRow(context.Background(),
		`SELECT exercise, rating FROM review_logs WHERE id = $1`, review["id"]).Scan(&stored, &rating); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(stored, &got)
	if got["answer"] != "ci2 tian3" || got["correct"] != false || got["suggested_rating"] != 1.0 || got["checker"] != "app" || rating != 2 {
		t.Fatalf("stored exercise = %s, rating %d", stored, rating)
	}

	// A self-rated review stores no exercise.
	a.must(200, me, "POST", "/v1/reviews", map[string]any{
		"id": newID(), "card_id": recognition, "rating": 3, "device_id": device,
		"reviewed_at": a.clock.Now().Format(time.RFC3339Nano),
	})
	var none int
	_ = a.pool.QueryRow(context.Background(), `SELECT count(*) FROM review_logs WHERE exercise IS NULL`).Scan(&none)
	if none != 1 {
		t.Fatalf("self-rated reviews without exercise = %d, want 1", none)
	}

	// Replaying the log gives the stored state: the exercise is never read.
	userID := uuid.MustParse(a.must(200, me, "GET", "/v1/me", nil)["id"].(string))
	if matched, err := a.study().RebuildCard(context.Background(), userID, uuid.MustParse(recall)); err != nil || !matched {
		t.Fatalf("rebuild matched=%v err=%v", matched, err)
	}

	// Bad exercises.
	bad := func(cardID string, ex map[string]any) map[string]any {
		return map[string]any{"id": newID(), "card_id": cardID, "rating": 3, "device_id": device,
			"reviewed_at": a.clock.Now().Format(time.RFC3339Nano), "exercise": ex}
	}
	ok := func() map[string]any {
		return map[string]any{"kind": "recall", "answer": "词典", "correct": true, "suggested_rating": 3, "checker": "app"}
	}
	with := func(k string, v any) map[string]any { e := ok(); e[k] = v; return e }
	a.must(422, me, "POST", "/v1/reviews", bad(recognition, ok())) // a recall answer on a recognition card
	a.must(422, me, "POST", "/v1/reviews", bad(recall, with("kind", "translate")))
	a.must(422, me, "POST", "/v1/reviews", bad(recall, with("suggested_rating", 0)))
	a.must(422, me, "POST", "/v1/reviews", bad(recall, with("checker", "teacher")))
	long := make([]rune, 501)
	for i := range long {
		long[i] = '词'
	}
	a.must(422, me, "POST", "/v1/reviews", bad(recall, with("answer", string(long))))
	a.must(200, me, "POST", "/v1/reviews", bad(recall, ok()))
}
