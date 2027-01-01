package learner

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"

	"github.com/google/uuid"

	"github.com/Nich728/fuxi/internal/platform/principal"
)

// Decks is what words for you needs from internal/study (SYSTEM_DESIGN §9.10).
type Decks interface {
	// NotedWords reports which of the words have a note in any of the user's
	// decks, suspended or not, by entry id and by hanzi.
	NotedWords(ctx context.Context, userID uuid.UUID, entryIDs []int64, hanzi []string) (map[int64]bool, map[string]bool, error)
	// StudyDate is the date of the user's current study day (§6.4).
	StudyDate(p principal.Principal) (string, error)
}

// Word is a dictionary word as words for you shows it.
type Word struct {
	EntryID    int64  `json:"entry_id"`
	Simplified string `json:"simplified"`
	Pinyin     string `json:"pinyin"`
	Meaning    string `json:"meaning"`
}

// Suggestions is words for you on the home screen (GET /v1/learner/suggestions).
type Suggestions struct {
	// Band is the learner's current band (1–7, 7 for HSK 7–9), or nil
	// before a check or a hand-set level.
	Band  *int   `json:"band"`
	Words []Word `json:"words"`
}

// Words for you takes MaxSuggestions words from windows of SuggestWindow
// candidates (SYSTEM_DESIGN §9.10).
const (
	MaxSuggestions = 5
	SuggestWindow  = 50
)

// Suggest returns up to five words worth learning next (SYSTEM_DESIGN §9.10,
// PRD V11): words of the learner's band and the one above, most frequent
// first, without the ones Knowledge() calls known or learning and the ones
// already in a deck. The 50 most frequent candidates are shuffled with a seed
// of the user and the study day, so the list holds for the day; a word
// dropping out leaves the others where they are. When fewer than five of
// them survive, the next 50 follow the same way.
func (s *Service) Suggest(ctx context.Context, p principal.Principal) (Suggestions, error) {
	out := Suggestions{Words: []Word{}}
	prof, err := s.Profile(ctx, p.UserID)
	if err != nil || prof == nil {
		return out, err
	}
	band := min(max(int(math.Floor(prof.Level)), 1), Bands)
	out.Band = &band
	bands := []int{band}
	if band < Bands {
		bands = append(bands, band+1)
	}
	words, err := s.bands.BandWords(ctx, bands)
	if err != nil {
		return out, fmt.Errorf("band words: %w", err)
	}
	if len(words) == 0 {
		return out, nil
	}
	ids := make([]int64, len(words))
	hanzi := make([]string, len(words))
	for i, w := range words {
		ids[i], hanzi[i] = w.EntryID, w.Simplified
	}
	known, err := s.Knowledge(ctx, p.UserID, ids)
	if err != nil {
		return out, err
	}
	notedIDs, notedHanzi, err := s.decks.NotedWords(ctx, p.UserID, ids, hanzi)
	if err != nil {
		return out, fmt.Errorf("noted words: %w", err)
	}
	day, err := s.decks.StudyDate(p)
	if err != nil {
		return out, fmt.Errorf("study date: %w", err)
	}
	rng := rand.New(rand.NewPCG(daySeed(p.UserID, day)))
	for start := 0; start < len(words) && len(out.Words) < MaxSuggestions; start += SuggestWindow {
		window := append([]Word(nil), words[start:min(start+SuggestWindow, len(words))]...)
		rng.Shuffle(len(window), func(i, j int) { window[i], window[j] = window[j], window[i] })
		for _, w := range window {
			if st := known[w.EntryID].Status; st == Known || st == Learning || notedIDs[w.EntryID] || notedHanzi[w.Simplified] {
				continue
			}
			out.Words = append(out.Words, w)
			if len(out.Words) == MaxSuggestions {
				break
			}
		}
	}
	return out, nil
}

// daySeed is the shuffle seed for a user's study day.
func daySeed(userID uuid.UUID, day string) (uint64, uint64) {
	h := fnv.New128a()
	h.Write(userID[:])
	h.Write([]byte(day))
	sum := h.Sum(nil)
	var a, b uint64
	for i := range 8 {
		a = a<<8 | uint64(sum[i])
		b = b<<8 | uint64(sum[8+i])
	}
	return a, b
}
