package main

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// TestWordsForYou covers words for you on the home screen (SYSTEM_DESIGN
// §9.10; PRD V11, FR-V-10): nothing before a level, candidates from the
// learner's band and the one above, known and noted words left out, a list
// that holds for the study day and changes the next, and one user's words
// never affecting another's.
func TestWordsForYou(t *testing.T) {
	a := newTestAPI(t)
	ctx := context.Background()
	const alice, bob = "alice@example.com", "bob@example.com"

	// Eight words in each of HSK 1 to 4, most frequent first within a band.
	hanzi := []rune("一二三四五六七八九十百千万天地人山水火木金土日月风云雨雪花草鸟鱼")
	band := map[float64]int{} // entry id → HSK band
	rank := 1
	for b := 1; b <= 4; b++ {
		for i := range 8 {
			h := string(hanzi[(b-1)*8+i])
			id := a.addEntry(h, "yi1", "yī", fmt.Sprintf("word %d of HSK %d", i+1, b))
			if _, err := a.pool.Exec(ctx, `UPDATE dict_entries SET hsk_level = $2, frequency_rank = $3 WHERE id = $1`, id, b, rank); err != nil {
				t.Fatal(err)
			}
			band[float64(id)] = b
			rank++
		}
	}
	suggest := func(email string) (any, []map[string]any) {
		t.Helper()
		r := a.must(200, email, "GET", "/v1/learner/suggestions", nil)
		return r["band"], list(r, "words")
	}
	ids := func(ws []map[string]any) []float64 {
		out := make([]float64, len(ws))
		for i, w := range ws {
			out[i] = w["entry_id"].(float64)
		}
		return out
	}
	bandsOf := func(ws []map[string]any) map[int]bool {
		out := map[int]bool{}
		for _, w := range ws {
			out[band[w["entry_id"].(float64)]] = true
		}
		return out
	}

	// No level yet: no band and no words.
	if b, ws := suggest(alice); b != nil || len(ws) != 0 {
		t.Fatalf("before a level: band %v, words %v", b, ws)
	}

	// A level of 2 set by hand: HSK 1 and 2 are assumed known, so the five
	// words all come from HSK 3, the band above.
	a.must(200, alice, "PUT", "/v1/learner/profile/level", map[string]any{"band": 2})
	b, ws := suggest(alice)
	if b != 2.0 || len(ws) != 5 || !onlyBands(bandsOf(ws), 3) {
		t.Fatalf("at level 2: band %v, words %v", b, ws)
	}
	if w := ws[0]; w["simplified"] == "" || w["pinyin"] != "yī" || w["meaning"] == "" {
		t.Fatalf("word = %v", w)
	}

	// At 2.6 with nothing assumed known (for Alice and Bob both), the
	// candidates are HSK 2 and 3 only.
	a.must(200, bob, "PUT", "/v1/learner/profile/level", map[string]any{"band": 2})
	if _, err := a.pool.Exec(ctx, `UPDATE learner_profiles SET level = 2.6, assumed_known_bands = '{}'`); err != nil {
		t.Fatal(err)
	}
	b, ws = suggest(alice)
	for bb := range bandsOf(ws) {
		if bb != 2 && bb != 3 {
			t.Fatalf("at 2.6: a word from HSK %d in %v", bb, ws)
		}
	}
	if b != 2.0 || len(ws) != 5 {
		t.Fatalf("at 2.6: band %v, words %v", b, ws)
	}
	_, bobBefore := suggest(bob)

	// The same list on a second visit the same day.
	if _, again := suggest(alice); !slices.Equal(ids(again), ids(ws)) {
		t.Fatalf("second visit: %v, first %v", ids(again), ids(ws))
	}

	// A word marked known and a word added to a deck (its card then
	// suspended) drop out; the rest keep their places.
	known, noted := ws[0]["entry_id"].(float64), ws[1]["entry_id"].(float64)
	a.must(200, alice, "PUT", fmt.Sprintf("/v1/knowledge/%d", int64(known)), map[string]any{"status": "known"})
	deck := newID()
	a.must(200, alice, "POST", "/v1/decks", map[string]any{"id": deck, "name": "Words"})
	n := a.must(200, alice, "POST", "/v1/decks/"+deck+"/notes", map[string]any{"id": newID(), "entry_id": int64(noted)})
	a.must(204, alice, "PATCH", fmt.Sprintf("/v1/cards/%s", list(n, "cards")[0]["id"]), map[string]any{"suspended": true})
	_, after := suggest(alice)
	got := ids(after)
	if len(got) != 5 || slices.Contains(got, known) || slices.Contains(got, noted) || !slices.Equal(got[:3], ids(ws)[2:]) {
		t.Fatalf("after marking %v known and noting %v: %v (was %v)", known, noted, got, ids(ws))
	}

	// Alice's words and level don't touch Bob's list.
	if _, bobAfter := suggest(bob); !slices.Equal(ids(bobAfter), ids(bobBefore)) {
		t.Fatalf("Bob's list changed with Alice's data: %v, was %v", ids(bobAfter), ids(bobBefore))
	}

	// The study day starts at 4 am in Jakarta: 3 am the next morning is still
	// today, 5 am is a new day with a new list.
	a.clock.Set(time.Date(2026, 11, 14, 20, 0, 0, 0, time.UTC)) // 03:00 on the 15th in Jakarta
	if _, late := suggest(alice); !slices.Equal(ids(late), got) {
		t.Fatalf("3 am, same study day: %v, was %v", ids(late), got)
	}
	a.clock.Set(time.Date(2026, 11, 14, 22, 0, 0, 0, time.UTC)) // 05:00
	_, next := suggest(alice)
	if len(next) != 5 || slices.Equal(ids(next), got) {
		t.Fatalf("next study day: %v, was %v", ids(next), got)
	}
	if slices.Contains(ids(next), known) || slices.Contains(ids(next), noted) {
		t.Fatalf("next day brought back a known or noted word: %v", ids(next))
	}
}

// onlyBands reports whether set holds exactly the given bands.
func onlyBands(set map[int]bool, bands ...int) bool {
	if len(set) != len(bands) {
		return false
	}
	for _, b := range bands {
		if !set[b] {
			return false
		}
	}
	return true
}
