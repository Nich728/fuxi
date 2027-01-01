package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Nich728/fuxi/internal/dictionary"
	"github.com/Nich728/fuxi/internal/learner"
)

// TestPlacementCheck plays the vocabulary check through the API (SYSTEM_DESIGN
// §9.3–9.5, §9.8): screens, meaning questions, the result with its made-up
// words revealed, sharpening, applying the answers, retakes that skip
// made-up words already seen, and checks abandoned after a day.
func TestPlacementCheck(t *testing.T) {
	a := newTestAPI(t)
	ctx := context.Background()
	const me = "me@example.com"

	// Ten words in every band, each with a meaning of its own.
	meaning := map[string]string{} // hanzi → its meaning
	entry := map[string]int64{}
	r := rune(0x4E00)
	for band := 1; band <= 7; band++ {
		for i := range 10 {
			hanzi, m := string(r), fmt.Sprintf("meaning %d.%d", band, i)
			r++
			id := a.addEntry(hanzi, "zi4", "zì", m+"; another sense")
			if _, err := a.pool.Exec(ctx, `UPDATE dict_entries SET hsk_level = $2, frequency_rank = $3 WHERE id = $1`, id, band, i+1); err != nil {
				t.Fatal(err)
			}
			meaning[hanzi], entry[hanzi] = m, id
		}
	}
	decoy := map[string]bool{}
	rows, err := a.pool.Query(ctx, `SELECT text FROM pseudo_words`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		decoy[s] = true
	}
	rows.Close()

	// A word marked known by hand before the check keeps its manual row.
	first := string(rune(0x4E00))
	a.must(200, me, "PUT", "/v1/knowledge/"+itoa(entry[first]), map[string]any{"status": "known"})

	path := func(id string, rest string) string { return "/v1/placement/sessions/" + id + rest }
	a.must(422, me, "POST", "/v1/placement/sessions", map[string]any{"id": newID(), "self_report": "forever"})
	a.must(422, me, "POST", "/v1/placement/sessions", map[string]any{"self_report": "never"})

	// play answers like a learner who knows every real word and taps none
	// of the made-up ones, until the result. It returns the made-up words
	// shown and the last view.
	play := func(id string, v map[string]any) (map[string]bool, map[string]any) {
		t.Helper()
		seen := map[string]bool{}
		for range 40 {
			step := v["step"].(map[string]any)
			switch step["kind"] {
			case "screen":
				screen := step["screen"].(map[string]any)
				words := list(screen, "words")
				if len(words) != 5 {
					t.Fatalf("screen has %d words: %v", len(words), screen)
				}
				tapped, decoys := []int{}, 0
				for _, w := range words {
					text := w["text"].(string)
					if decoy[text] {
						decoys++
						seen[text] = true
						continue
					}
					tapped = append(tapped, int(w["slot"].(float64)))
				}
				if decoys > 1 {
					t.Fatalf("screen %v shows %d made-up words", screen["n"], decoys)
				}
				n := int(screen["n"].(float64))
				v = a.must(200, me, "POST", path(id, fmt.Sprintf("/screens/%d", n)), map[string]any{"tapped": tapped})
				// Sending the same screen again changes nothing.
				if again := a.must(200, me, "POST", path(id, fmt.Sprintf("/screens/%d", n)), map[string]any{"tapped": []int{}}); fmt.Sprint(again) != fmt.Sprint(v) {
					t.Fatalf("resent screen %d = %v, want %v", n, again, v)
				}
			case "question":
				q := step["question"].(map[string]any)
				options := q["options"].([]any)
				if len(options) != 4 {
					t.Fatalf("question has %d options: %v", len(options), q)
				}
				var choice any // a made-up word: not sure
				for i, o := range options {
					if o == meaning[q["text"].(string)] {
						choice = i
					}
				}
				if choice == nil && !decoy[q["text"].(string)] {
					t.Fatalf("question %v has no right option", q)
				}
				v = a.must(200, me, "POST", path(id, fmt.Sprintf("/questions/%v", q["seq"])), map[string]any{"choice": choice})
			case "result":
				return seen, v
			}
		}
		t.Fatal("the check never finished")
		return nil, nil
	}

	check := newID()
	v := a.must(201, me, "POST", "/v1/placement/sessions", map[string]any{"id": check, "self_report": "never"})
	if again := a.must(201, me, "POST", "/v1/placement/sessions", map[string]any{"id": check, "self_report": "gt_2y"}); fmt.Sprint(again) != fmt.Sprint(v) {
		t.Fatalf("retried start = %v, want %v", again, v)
	}
	s := v["session"].(map[string]any)
	screen := v["step"].(map[string]any)["screen"].(map[string]any)
	if s["status"] != "in_progress" || s["word_cap"] != 30.0 || s["screens_total"] != 6.0 || screen["n"] != 1.0 || screen["band"] != 1.0 {
		t.Fatalf("first view = %v", v)
	}
	a.must(409, me, "POST", path(check, "/screens/2"), map[string]any{"tapped": []int{}})
	a.must(422, me, "POST", path(check, "/screens/1"), map[string]any{"tapped": []int{5}})
	a.must(422, me, "POST", path(check, "/screens/1"), map[string]any{"tapped": []int{1, 1}})
	a.must(404, me, "POST", path(check, "/questions/99"), map[string]any{"choice": 0})
	a.must(409, me, "POST", path(check, "/apply"), map[string]any{"mode": "mark_known"})
	a.must(409, me, "POST", path(check, "/sharpen"), nil)
	if g := a.must(200, me, "GET", path(check, ""), nil); fmt.Sprint(g) != fmt.Sprint(v) {
		t.Fatalf("GET = %v, want %v", g, v)
	}

	seen, v := play(check, v)
	res := v["step"].(map[string]any)["result"].(map[string]any)
	if v["session"].(map[string]any)["status"] != "completed" || res["can_sharpen"] != true || res["applied"] != nil {
		t.Fatalf("result = %v", v)
	}
	// Knowing every word climbs the bands, so the level is well above 3.
	if res["level"].(float64) < 3 || res["known_words"].(float64) < 20 {
		t.Fatalf("level %v, known words %v", res["level"], res["known_words"])
	}
	decoys := res["decoys"].(map[string]any)
	if shown := decoys["shown"].([]any); len(shown) != len(seen) || len(shown) == 0 || len(decoys["tapped"].([]any)) != 0 {
		t.Fatalf("decoys = %v, seen %v", decoys, seen)
	}
	// Finishing saved the level from the check.
	if p, _ := a.must(200, me, "GET", "/v1/learner/profile", nil)["profile"].(map[string]any); p == nil || p["source"] != "placement" || p["prior_source"] != "placement" {
		t.Fatalf("profile after the check = %v", p)
	}

	// Sharpen: the same check goes on to 60 words, then finishes again.
	v = a.must(200, me, "POST", path(check, "/sharpen"), nil)
	if v["session"].(map[string]any)["word_cap"] != 60.0 || v["step"].(map[string]any)["kind"] != "screen" {
		t.Fatalf("after sharpen = %v", v)
	}
	more, _ := play(check, v)
	if len(more) == 0 {
		t.Fatal("the sharpened screens showed no made-up words")
	}
	if res := a.must(200, me, "GET", path(check, ""), nil)["step"].(map[string]any)["result"].(map[string]any); res["can_sharpen"] != false {
		t.Fatalf("a sharpened check can be sharpened again: %v", res)
	}
	for w := range more {
		seen[w] = true
	}
	a.must(409, me, "POST", path(check, "/sharpen"), nil)

	// Apply: the answers become word knowledge, except what the user said by hand.
	a.must(422, me, "POST", path(check, "/apply"), map[string]any{"mode": "verify_later"})
	a.must(422, me, "POST", path(check, "/apply"), map[string]any{"mode": "guess"})
	v = a.must(200, me, "POST", path(check, "/apply"), map[string]any{"mode": "mark_known"})
	if res := v["step"].(map[string]any)["result"].(map[string]any); res["applied"] != "mark_known" || res["can_sharpen"] != false {
		t.Fatalf("after apply = %v", v)
	}
	a.must(200, me, "POST", path(check, "/apply"), map[string]any{"mode": "mark_known"})
	var placed, manual int
	if err := a.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE source = 'placement' AND status = 'known' AND abs(confidence - 0.8) < 0.001),
		       count(*) FILTER (WHERE source = 'manual')
		FROM word_knowledge`).Scan(&placed, &manual); err != nil {
		t.Fatal(err)
	}
	if placed < 20 || manual != 1 {
		t.Fatalf("word knowledge: %d from the check, %d by hand", placed, manual)
	}

	// A retake never shows a made-up word from the first check.
	retake := newID()
	again, _ := play(retake, a.must(201, me, "POST", "/v1/placement/sessions", map[string]any{"id": retake, "self_report": "1_2y"}))
	for w := range again {
		if seen[w] {
			t.Fatalf("the retake showed %s again", w)
		}
	}

	// A check left for a day is scored from what was answered and closed.
	idle := newID()
	a.must(201, me, "POST", "/v1/placement/sessions", map[string]any{"id": idle, "self_report": "6_12m"})
	a.must(200, me, "POST", path(idle, "/screens/1"), map[string]any{"tapped": []int{0, 1, 2, 3, 4}})
	svc := learner.NewService(a.pool, a.clock, learnerCards{a.study()}, dictionary.NewService(a.pool))
	if n, err := svc.AbandonIdle(ctx); err != nil || n != 0 {
		t.Fatalf("abandon before a day = %d, %v", n, err)
	}
	a.clock.Advance(25 * time.Hour)
	if n, err := svc.AbandonIdle(ctx); err != nil || n != 1 {
		t.Fatalf("abandon after a day = %d, %v", n, err)
	}
	v = a.must(200, me, "GET", path(idle, ""), nil)
	if res, _ := v["step"].(map[string]any)["result"].(map[string]any); v["session"].(map[string]any)["status"] != "abandoned" || res == nil || res["rough"] != true || res["can_sharpen"] != false {
		t.Fatalf("abandoned check = %v", v)
	}
}
