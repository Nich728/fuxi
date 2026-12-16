package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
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

// TestExerciseCards covers tones, cloze and order cards (SYSTEM_DESIGN
// §6.3, §6.7; PRD R6, R9, FR-X-1, FR-X-2, FR-X-4): turning a type on gives
// the deck's words that card when a sentence fits, the cards unlock as the
// word matures, the queue carries their content, and turning a type off
// hides its cards without deleting them.
func TestExerciseCards(t *testing.T) {
	a := newTestAPI(t)
	const me = "owner@example.com"
	ctx := context.Background()
	ids := map[string]int64{}
	for _, e := range [][3]string{
		{"我", "wo3", "wǒ"}, {"有", "you3", "yǒu"}, {"一", "yi1", "yī"}, {"本", "ben3", "běn"},
		{"词典", "ci2 dian3", "cídiǎn"}, {"这", "zhe4", "zhè"}, {"很", "hen3", "hěn"}, {"好", "hao3", "hǎo"},
		{"了", "le5", "le"},
	} {
		ids[e[0]] = a.addEntry(e[0], e[1], e[2], "meaning of "+e[0])
	}
	a.addEntry("了", "liao3", "liǎo", "to finish")
	for i, s := range [][2]string{{"我有一本词典。", "I have a dictionary."}, {"这本词典很好。", "This dictionary is good."}} {
		var sid int64
		if err := a.pool.QueryRow(ctx, `INSERT INTO sentences (source, source_id, zh, en) VALUES ('tatoeba', $1, $2, $3) RETURNING id`,
			fmt.Sprint(i), s[0], s[1]).Scan(&sid); err != nil {
			t.Fatal(err)
		}
		if _, err := a.pool.Exec(ctx, `INSERT INTO sentence_words (sentence_id, entry_id) VALUES ($1, $2)`, sid, ids["词典"]); err != nil {
			t.Fatal(err)
		}
	}
	device := newID()
	a.must(200, me, "PUT", "/v1/devices/"+device, map[string]any{"name": "Pixel"})

	deck := newID()
	a.must(200, me, "POST", "/v1/decks", map[string]any{"id": deck, "name": "Words", "settings": map[string]any{"new_per_day": 50}})
	cidian, le := newID(), newID()
	a.must(200, me, "POST", "/v1/decks/"+deck+"/notes", map[string]any{"id": cidian, "entry_id": ids["词典"]})
	a.must(200, me, "POST", "/v1/decks/"+deck+"/notes", map[string]any{"id": le, "entry_id": ids["了"]})

	// Bad settings.
	a.must(422, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{"unlock_days": map[string]any{"recall": 3}}})
	a.must(422, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{"unlock_days": map[string]any{"tones": 400}}})

	// Turning the exercise types on: 词典 has sentences, 了 only gets tones.
	d := a.must(200, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{
		"card_types":  []string{"recognition", "recall", "tones", "cloze", "order"},
		"unlock_days": map[string]any{"tones": 1, "cloze": 1, "order": 1},
	}})
	if days := d["settings"].(map[string]any)["unlock_days"].(map[string]any); days["order"] != 1.0 {
		t.Fatalf("unlock_days = %v", days)
	}
	types := func(note string) []string {
		var out []string
		for _, c := range list(a.must(200, me, "GET", "/v1/notes/"+note, nil), "cards") {
			out = append(out, c["type"].(string))
		}
		slices.Sort(out)
		return out
	}
	if got := types(cidian); !slices.Equal(got, []string{"cloze", "order", "recall", "recognition", "tones"}) {
		t.Fatalf("词典 cards = %v", got)
	}
	if got := types(le); !slices.Equal(got, []string{"recall", "recognition", "tones"}) {
		t.Fatalf("了 cards = %v", got)
	}
	// Turning them on again adds nothing.
	a.must(200, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{"card_types": []string{"recognition", "recall", "tones", "cloze", "order"}}})
	if got := types(cidian); len(got) != 5 {
		t.Fatalf("词典 cards after a repeat = %v", got)
	}

	// Locked until the word matures: only recognition and recall are new.
	queueTypes := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		q := a.must(200, me, "GET", "/v1/study/queue", nil)
		for _, c := range append(list(q, "due"), list(q, "new")...) {
			out[c["note_id"].(string)+" "+c["type"].(string)] = c
		}
		return out
	}
	if q := queueTypes(); len(q) != 4 {
		t.Fatalf("queue before unlocking = %v", keys(q))
	}

	// Graduate 词典's recognition card: its interval is days, so its exercises unlock.
	recognition := ""
	for _, c := range list(a.must(200, me, "GET", "/v1/notes/"+cidian, nil), "cards") {
		if c["type"] == "recognition" {
			recognition = c["id"].(string)
		}
	}
	for range 2 {
		a.must(200, me, "POST", "/v1/reviews", map[string]any{"id": newID(), "card_id": recognition, "rating": 3,
			"device_id": device, "reviewed_at": a.clock.Now().Format(time.RFC3339Nano)})
		a.clock.Advance(10 * time.Minute)
	}
	q := queueTypes()
	pre := cidian
	tones, cloze, order := q[pre+" tones"], q[pre+" cloze"], q[pre+" order"]
	if tones == nil || cloze == nil || order == nil || q[le+" tones"] != nil {
		t.Fatalf("queue after unlocking = %v", keys(q))
	}

	ex := func(c map[string]any) map[string]any { return c["exercise"].(map[string]any) }
	if e := ex(tones); e["kind"] != "tones" || e["answer"] != "cídiǎn" || len(e["readings"].([]any)) != 1 {
		t.Fatalf("tones exercise = %v", e)
	}
	ce := ex(cloze)
	if ce["answer"] != "词典" || ce["before"].(string)+"词典"+ce["after"].(string) != ce["sentence"] ||
		ce["translation"] == "" || !slices.Contains(ce["choices"].([]any), any("词典")) || len(ce["choices"].([]any)) < 2 {
		t.Fatalf("cloze exercise = %v", ce)
	}
	oe := ex(order)
	var tokens []string
	for _, tok := range oe["tokens"].([]any) {
		tokens = append(tokens, tok.(string))
	}
	if len(tokens) != 5 || strings.Join(tokens, "") == oe["answer"] || !strings.HasPrefix(oe["sentence"].(string), oe["answer"].(string)) {
		t.Fatalf("order exercise = %v", oe)
	}
	// Reloading the queue shows the same exercise.
	if again := ex(queueTypes()[pre+" cloze"]); again["sentence_id"] != ce["sentence_id"] || fmt.Sprint(again["choices"]) != fmt.Sprint(ce["choices"]) {
		t.Fatalf("cloze changed on reload: %v vs %v", again, ce)
	}

	// An answered cloze card stores its sentence with the review.
	a.must(200, me, "POST", "/v1/reviews", map[string]any{"id": newID(), "card_id": cloze["card_id"], "rating": 3,
		"device_id": device, "reviewed_at": a.clock.Now().Format(time.RFC3339Nano),
		"exercise": map[string]any{"kind": "cloze", "sentence_id": ce["sentence_id"], "answer": "词典", "correct": true, "suggested_rating": 3, "checker": "app"}})
	var stored []byte
	_ = a.pool.QueryRow(ctx, `SELECT exercise FROM review_logs WHERE card_id = $1`, cloze["card_id"]).Scan(&stored)
	if !strings.Contains(string(stored), `"sentence_id"`) {
		t.Fatalf("stored exercise = %s", stored)
	}

	// Turning order off hides its card; turning it back on brings the same card back.
	a.must(200, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{"card_types": []string{"recognition", "recall", "tones", "cloze"}}})
	if q := queueTypes(); q[pre+" order"] != nil || q[pre+" cloze"] == nil {
		t.Fatalf("queue with order off = %v", keys(q))
	}
	a.must(200, me, "PATCH", "/v1/decks/"+deck, map[string]any{"settings": map[string]any{"card_types": []string{"recognition", "recall", "tones", "cloze", "order"}}})
	if q := queueTypes(); q[pre+" order"]["card_id"] != order["card_id"] {
		t.Fatalf("order card after turning it back on = %v", q[pre+" order"])
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
