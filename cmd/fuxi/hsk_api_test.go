package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/Nich728/fuxi/internal/jobs"
	"github.com/Nich728/fuxi/internal/platform/config"
)

// Decks started from an HSK level (SYSTEM_DESIGN §6.8, PRD L6).
func TestHSKDeck(t *testing.T) {
	a := newTestAPI(t)
	const me = "me@example.com"

	// HSK 1 in the test dictionary, with frequency ranks: 行 is tagged under two
	// readings and must become one note (the more frequent xíng); 猫 is HSK 2.
	level := func(id int64, hsk int, freq any) {
		t.Helper()
		if _, err := a.pool.Exec(context.Background(),
			`UPDATE dict_entries SET hsk_level = $2, frequency_rank = $3 WHERE id = $1`, id, hsk, freq); err != nil {
			t.Fatal(err)
		}
	}
	xing := a.addEntry("行", "xing2", "xíng", "to walk", "OK")
	hang := a.addEntry("行", "hang2", "háng", "row", "profession")
	ai := a.addEntry("爱", "ai4", "ài", "to love")
	ba := a.addEntry("八", "ba1", "bā", "eight")
	cidian := a.addEntry("词典", "ci2 dian3", "cídiǎn", "dictionary")
	mao := a.addEntry("猫", "mao1", "māo", "cat")
	level(xing, 1, 30)
	level(hang, 1, nil)
	level(ai, 1, 50)
	level(ba, 1, 200)
	level(cidian, 1, 900)
	level(mao, 2, 10)

	deck := newID()
	a.must(200, me, "POST", "/v1/decks", map[string]any{"id": deck, "name": "HSK 1"})
	// Already in the deck, and already known: both skipped.
	a.must(200, me, "POST", "/v1/decks/"+deck+"/notes", map[string]any{"id": newID(), "entry_id": ai})
	a.must(200, me, "PUT", "/v1/knowledge/"+itoa(cidian), map[string]any{"status": "known"})

	path := "/v1/decks/" + deck + "/hsk"
	importID := newID()
	job := a.must(202, me, "POST", path, map[string]any{"import_id": importID, "level": 1})["job_id"].(float64)
	if again := a.must(202, me, "POST", path, map[string]any{"import_id": importID, "level": 1})["job_id"].(float64); again != job {
		t.Fatalf("retried request made job %v, want %v", again, job)
	}
	a.must(422, me, "POST", path, map[string]any{"import_id": newID(), "level": 9})
	a.must(422, me, "POST", path, map[string]any{"level": 1})
	a.must(404, me, "POST", "/v1/decks/"+newID()+"/hsk", map[string]any{"import_id": newID(), "level": 1})

	if ran, err := a.worker().RunOnce(context.Background()); !ran || err != nil {
		t.Fatalf("worker ran=%v err=%v", ran, err)
	}
	s := a.must(200, me, "GET", fmt.Sprintf("/v1/jobs/%d", int64(job)), nil)
	res, ok := s["result"].(map[string]any)
	if !ok {
		t.Fatalf("job = %v", s)
	}
	if s["status"] != "succeeded" || res["imported"] != 2.0 || res["skipped"] != 1.0 || res["known"] != 1.0 || res["failed"] != 0.0 {
		t.Fatalf("job = %v", s)
	}

	// The level's words, most frequent first, with the dictionary's fields.
	// (The hand-added 爱 sorts by its own id; the test clock is fixed, so only
	// the HSK notes' relative order is meaningful here.)
	var got []string
	for _, n := range list(a.must(200, me, "GET", "/v1/decks/"+deck+"/notes", nil), "notes") {
		if n["origin"] != "hsk" {
			continue
		}
		f := n["fields"].(map[string]any)
		got = append(got, fmt.Sprintf("%s %s %v", f["hanzi"], f["pinyin"], n["entry_id"]))
	}
	if want := []string{fmt.Sprintf("行 xíng %v", xing), fmt.Sprintf("八 bā %v", ba)}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("hsk notes = %v, want %v", got, want)
	}
	// New cards come in that order too.
	pos := map[string]int{}
	for i, c := range list(a.must(200, me, "GET", "/v1/study/queue", nil), "new") {
		if h := c["fields"].(map[string]any)["hanzi"].(string); pos[h] == 0 {
			pos[h] = i + 1
		}
	}
	if pos["行"] == 0 || pos["八"] == 0 || pos["行"] > pos["八"] {
		t.Fatalf("new card positions = %v", pos)
	}

	// Running the same import again adds nothing.
	job2 := a.must(202, me, "POST", path, map[string]any{"import_id": newID(), "level": 1})["job_id"].(float64)
	if ran, err := a.worker().RunOnce(context.Background()); !ran || err != nil {
		t.Fatalf("worker ran=%v err=%v", ran, err)
	}
	res = a.must(200, me, "GET", fmt.Sprintf("/v1/jobs/%d", int64(job2)), nil)["result"].(map[string]any)
	if res["imported"] != 0.0 || res["skipped"] != 3.0 || res["known"] != 1.0 {
		t.Fatalf("second import = %v", res)
	}
}

// worker returns the job worker with reminders off.
func (a *testAPI) worker() *jobs.Worker {
	w, _, _ := newWorker(a.pool, a.clock, a.log, config.Push{}, nil)
	return w
}
