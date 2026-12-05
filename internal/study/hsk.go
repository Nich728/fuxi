package study

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Nich728/fuxi/internal/jobs"
	"github.com/Nich728/fuxi/internal/study/studydb"
)

// JobHSKDeck is the job kind that adds an HSK level's words to a deck
// (SYSTEM_DESIGN §6.8).
const JobHSKDeck = "deck.hsk"

// hskPayload is the deck.hsk job payload.
type hskPayload struct {
	ImportID  uuid.UUID `json:"import_id"`
	DeckID    uuid.UUID `json:"deck_id"`
	Level     int       `json:"level"`
	StartedAt time.Time `json:"started_at"`
}

// StartHSK checks the deck and the level, then enqueues the job that adds
// the level's words to the deck. importID is client-generated, so a retried
// request returns the same job. Level 7 is the combined 7–9 band.
func (s *Service) StartHSK(ctx context.Context, userID, deckID, importID uuid.UUID, level int) (int64, error) {
	if importID == uuid.Nil {
		return 0, invalid("import id is required")
	}
	if level < 1 || level > 7 {
		return 0, invalid("level must be 1 to 6, or 7 for the 7–9 band")
	}
	if _, err := s.Deck(ctx, userID, deckID); err != nil {
		return 0, err
	}
	return jobs.Enqueue(ctx, s.pool, s.clock, jobs.New{
		Kind:      JobHSKDeck,
		UserID:    userID,
		DedupeKey: fmt.Sprintf("%s:%s:%s", JobHSKDeck, userID, importID),
		Payload:   hskPayload{ImportID: importID, DeckID: deckID, Level: level, StartedAt: s.clock.Now()},
	})
}

// HSKDeckJob runs a deck.hsk job. Each word becomes a note copied from its
// dictionary entry (ADR-0009), in the dictionary's order, most frequent
// first. Words already in the deck and words the user knows are skipped.
// Note ids come from the import id and the word's position, as for CSV rows,
// so new cards are introduced in that order and a retried job writes nothing
// twice.
func (s *Service) HSKDeckJob(ctx context.Context, j jobs.Job) (any, error) {
	var p hskPayload
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return nil, jobs.Permanent(fmt.Errorf("decode payload: %w", err))
	}
	deck, err := s.Deck(ctx, j.UserID, p.DeckID)
	if errors.Is(err, ErrNotFound) {
		return nil, jobs.Permanent(errors.New("deck no longer exists"))
	}
	if err != nil {
		return nil, err
	}
	words, err := s.dict.LevelWords(ctx, p.Level)
	if err != nil {
		return nil, err
	}
	known := map[int64]bool{}
	if s.known != nil && len(words) > 0 {
		ids := make([]int64, len(words))
		for i, w := range words {
			ids[i] = w.ID
		}
		if known, err = s.known.KnownEntries(ctx, j.UserID, ids); err != nil {
			return nil, fmt.Errorf("known words: %w", err)
		}
	}
	params, err := s.params.UserParams(ctx, j.UserID)
	if err != nil {
		return nil, err
	}

	res := ImportResult{Errors: []RowError{}}
	for start := 0; start < len(words); start += csvBatch {
		batch := words[start:min(start+csvBatch, len(words))]
		err := s.inTx(ctx, func(q *studydb.Queries, _ pgx.Tx) error {
			for i, w := range batch {
				pos := start + i + 1
				if known[w.ID] {
					res.Known++
					continue
				}
				exists, err := q.DeckHasHanzi(ctx, studydb.DeckHasHanziParams{DeckID: deck.ID, UserID: j.UserID, Hanzi: w.Hanzi})
				if err != nil {
					return fmt.Errorf("check duplicate: %w", err)
				}
				if exists {
					res.Skipped++
					continue
				}
				id := w.ID
				n := NewNote{
					ID:      rowNoteID(p.ImportID, p.StartedAt, pos),
					Kind:    "word",
					Origin:  "hsk",
					EntryID: &id,
					Tags:    []string{},
					Fields:  Fields{Hanzi: w.Hanzi, Pinyin: w.Pinyin, Meaning: w.Meaning},
				}
				if err := n.Fields.validate(); err != nil {
					res.Failed++
					if len(res.Errors) < maxRowErrors {
						res.Errors = append(res.Errors, RowError{Line: pos, Message: fmt.Sprintf("%s: %v", w.Hanzi, err)})
					}
					continue
				}
				if _, err := s.insertNote(ctx, q, j.UserID, deck, n, params.Version, s.clock.Now()); err != nil {
					return err
				}
				res.Imported++
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}
