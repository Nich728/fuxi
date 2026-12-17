package learner

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Nich728/fuxi/internal/learner/learnerdb"
)

// CardEvidence is one reviewed, unsuspended recognition card of a word
// (rule 1 of SYSTEM_DESIGN §9.6), as internal/study reports it.
type CardEvidence struct {
	EntryID    int64
	Stability  float64 // days
	LastRating int     // 1 again … 4 easy
}

// knownStability is the stability, in days, from which a recognition card
// says its word is known (SYSTEM_DESIGN §9.6).
const knownStability = 21

// known reports what one card says: known once it's stable and wasn't just failed.
func (c CardEvidence) known() bool { return c.Stability >= knownStability && c.LastRating != 1 }

// Statuses of a word.
const (
	Known    = "known"
	Learning = "learning"
	Unknown  = "unknown"
)

// WordStatus is how the user stands on one word, and which rule said so.
type WordStatus struct {
	Status string `json:"status"` // known | learning | unknown
	// Reason: card (a reviewed recognition card), placement, manual or review
	// (a word_knowledge row), assumed (the word's band is assumed known) or
	// none.
	Reason string `json:"reason"`
}

// Knowledge reports how the user stands on each entry, in priority order:
// direct evidence beats assumptions (SYSTEM_DESIGN §9.6).
//
//  1. A reviewed, unsuspended recognition card: known if its stability is at
//     least 21 days and its last rating wasn't Again; otherwise learning.
//  2. A word_knowledge row: its status.
//  3. The word's band is in assumed_known_bands: known.
//  4. Otherwise unknown.
func (s *Service) Knowledge(ctx context.Context, userID uuid.UUID, entryIDs []int64) (map[int64]WordStatus, error) {
	out := make(map[int64]WordStatus, len(entryIDs))
	if len(entryIDs) == 0 {
		return out, nil
	}
	cards, err := s.cards.RecognitionEvidence(ctx, userID, entryIDs)
	if err != nil {
		return nil, fmt.Errorf("card evidence: %w", err)
	}
	for _, c := range cards {
		// A word in two decks has two cards: either one knowing it is enough.
		if c.known() {
			out[c.EntryID] = WordStatus{Known, "card"}
		} else if _, ok := out[c.EntryID]; !ok {
			out[c.EntryID] = WordStatus{Learning, "card"}
		}
	}
	rows, err := s.q.ListKnowledge(ctx, learnerdb.ListKnowledgeParams{UserID: userID, EntryIds: entryIDs})
	if err != nil {
		return nil, fmt.Errorf("list knowledge: %w", err)
	}
	for _, r := range rows {
		if _, ok := out[r.EntryID]; !ok {
			out[r.EntryID] = WordStatus{r.Status, r.Source}
		}
	}
	var rest []int64
	for _, id := range entryIDs {
		if _, ok := out[id]; !ok {
			rest = append(rest, id)
		}
	}
	if len(rest) > 0 {
		assumed, err := s.assumedBands(ctx, userID)
		if err != nil {
			return nil, err
		}
		var bands map[int64]int
		if len(assumed) > 0 {
			if bands, err = s.bands.EntryBands(ctx, rest); err != nil {
				return nil, fmt.Errorf("entry bands: %w", err)
			}
		}
		for _, id := range rest {
			if b, ok := bands[id]; ok && slices.Contains(assumed, b) {
				out[id] = WordStatus{Known, "assumed"}
			} else {
				out[id] = WordStatus{Unknown, "none"}
			}
		}
	}
	return out, nil
}

// assumedBands returns the bands the user's profile treats as known, or none
// without a profile.
func (s *Service) assumedBands(ctx context.Context, userID uuid.UUID) ([]int, error) {
	p, err := s.q.GetProfile(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load profile: %w", err)
	}
	out := make([]int, len(p.AssumedKnownBands))
	for i, b := range p.AssumedKnownBands {
		out[i] = int(b)
	}
	return out, nil
}

// ReviewFailed runs inside a review's transaction when a word's recognition
// or recall card is rated Again: a word marked known stops counting as known
// (SYSTEM_DESIGN §9.7, PRD FR-V-7).
func (s *Service) ReviewFailed(ctx context.Context, tx pgx.Tx, userID uuid.UUID, entryID int64) error {
	_, err := s.q.WithTx(tx).FailKnown(ctx, learnerdb.FailKnownParams{
		UserID: userID, EntryID: entryID, FieldHlc: s.hlc.Stamp("status"), UpdatedAt: s.clock.Now(),
	})
	if err != nil {
		return fmt.Errorf("fail known word: %w", err)
	}
	return nil
}
