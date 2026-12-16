package dictionary

import (
	"context"
	"fmt"
)

// ExerciseSentence is a sentence an exercise can use, already split into
// words (SYSTEM_DESIGN §6.7).
type ExerciseSentence struct {
	ID     int64
	ZH     string
	EN     string
	Tokens []string // nil when the sentence can't be put in order (see Segmenter.Tokens)
}

// ExerciseSentences returns, for each entry, up to 20 sentences that contain
// it and have an English translation, easiest and shortest first.
func (s *Service) ExerciseSentences(ctx context.Context, entryIDs []int64) (map[int64][]ExerciseSentence, error) {
	out := map[int64][]ExerciseSentence{}
	if len(entryIDs) == 0 {
		return out, nil
	}
	seg, err := s.segmenter(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListExerciseSentences(ctx, entryIDs)
	if err != nil {
		return nil, fmt.Errorf("list exercise sentences: %w", err)
	}
	for _, r := range rows {
		tokens, ok := seg.Tokens(r.Zh)
		if !ok {
			tokens = nil
		}
		out[r.EntryID] = append(out[r.EntryID], ExerciseSentence{ID: r.ID, ZH: r.Zh, EN: r.En, Tokens: tokens})
	}
	return out, nil
}
