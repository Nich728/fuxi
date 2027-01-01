package main

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Nich728/fuxi/internal/dictionary"
	"github.com/Nich728/fuxi/internal/identity"
	"github.com/Nich728/fuxi/internal/learner"
	"github.com/Nich728/fuxi/internal/platform/clock"
	"github.com/Nich728/fuxi/internal/platform/config"
	"github.com/Nich728/fuxi/internal/platform/principal"
	"github.com/Nich728/fuxi/internal/reminders"
	"github.com/Nich728/fuxi/internal/study"
)

// studyDictionary gives internal/study the dictionary lookups it needs
// through study's own small interface (SYSTEM_DESIGN §2, package rule).
type studyDictionary struct{ svc *dictionary.Service }

func (d studyDictionary) Entry(ctx context.Context, id int64) (study.DictEntry, error) {
	e, err := d.svc.Lookup(ctx, id)
	if errors.Is(err, dictionary.ErrNotFound) {
		return study.DictEntry{}, study.ErrNoEntry
	}
	if err != nil {
		return study.DictEntry{}, err
	}
	return toStudyEntry(e), nil
}

func (d studyDictionary) Headword(ctx context.Context, hanzi string) ([]study.DictEntry, error) {
	es, err := d.svc.Headword(ctx, hanzi)
	if err != nil {
		return nil, err
	}
	out := make([]study.DictEntry, len(es))
	for i, e := range es {
		out[i] = toStudyEntry(e)
	}
	return out, nil
}

func (d studyDictionary) LevelWords(ctx context.Context, level int) ([]study.DictEntry, error) {
	es, err := d.svc.LevelWords(ctx, level)
	if err != nil {
		return nil, err
	}
	out := make([]study.DictEntry, len(es))
	for i, e := range es {
		out[i] = toStudyEntry(e)
	}
	return out, nil
}

func (d studyDictionary) Sentences(ctx context.Context, entryIDs []int64) (map[int64][]study.Sentence, error) {
	byEntry, err := d.svc.ExerciseSentences(ctx, entryIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]study.Sentence, len(byEntry))
	for id, ss := range byEntry {
		for _, s := range ss {
			out[id] = append(out[id], study.Sentence{ID: s.ID, ZH: s.ZH, EN: s.EN, Tokens: s.Tokens})
		}
	}
	return out, nil
}

func toStudyEntry(e dictionary.Entry) study.DictEntry {
	return study.DictEntry{ID: e.ID, Hanzi: e.Simplified, Pinyin: e.Pinyin, Meaning: strings.Join(e.Definitions, "; ")}
}

// reminderStudy gives internal/reminders what's left to study today, from
// the home screen's summary (SYSTEM_DESIGN §6.6).
type reminderStudy struct{ svc *study.Service }

func (s reminderStudy) Today(ctx context.Context, p principal.Principal) (reminders.Today, error) {
	sum, err := s.svc.Summary(ctx, p)
	if err != nil {
		return reminders.Today{}, err
	}
	t := reminders.Today{Due: sum.DueCount, New: sum.NewCount}
	if n := len(sum.Days); n > 0 {
		t.ReviewedToday = sum.Days[n-1].Reviews
	}
	return t, nil
}

// newReminders returns the reminders service; with no VAPID keys it is off.
// sender replaces Web Push in tests; nil means the real one.
func newReminders(pool reminders.DB, clk clock.Clock, ids *identity.Service, studySvc *study.Service,
	push config.Push, sender reminders.Sender) *reminders.Service {
	if sender == nil && push.Enabled() {
		sender = reminders.WebPush{PublicKey: push.PublicKey, PrivateKey: push.PrivateKey, Subject: push.Subject}
	}
	return reminders.NewService(pool, clk, ids, reminderStudy{studySvc}, sender, push.PublicKey)
}

// learnerCards gives internal/learner what it needs from internal/study:
// suspending a word's new cards, its recognition cards as evidence, and for
// words for you the words already in decks and the study day.
type learnerCards struct{ *study.Service }

func (c learnerCards) RecognitionEvidence(ctx context.Context, userID uuid.UUID, entryIDs []int64) ([]learner.CardEvidence, error) {
	es, err := c.Service.RecognitionEvidence(ctx, userID, entryIDs)
	if err != nil {
		return nil, err
	}
	out := make([]learner.CardEvidence, len(es))
	for i, e := range es {
		out[i] = learner.CardEvidence{EntryID: e.EntryID, Stability: e.Stability, LastRating: e.LastRating}
	}
	return out, nil
}

// learnerDict gives internal/learner the dictionary's HSK bands and, for
// words for you, a band's words (SYSTEM_DESIGN §9.10).
type learnerDict struct{ *dictionary.Service }

func (d learnerDict) BandWords(ctx context.Context, bands []int) ([]learner.Word, error) {
	es, err := d.Service.BandWords(ctx, bands)
	if err != nil {
		return nil, err
	}
	out := make([]learner.Word, len(es))
	for i, e := range es {
		out[i] = learner.Word{EntryID: e.ID, Simplified: e.Simplified, Pinyin: e.Pinyin, Meaning: strings.Join(e.Definitions, "; ")}
	}
	return out, nil
}

// newLearner returns the learner service wired to study and the dictionary.
func newLearner(pool *pgxpool.Pool, clk clock.Clock, studySvc *study.Service, dictSvc *dictionary.Service) *learner.Service {
	return learner.NewService(pool, clk, learnerCards{studySvc}, learnerCards{studySvc}, learnerDict{dictSvc})
}

// learnerWords gives the vocabulary check each HSK band's words from
// internal/dictionary, one entry per word, with its first definition.
type learnerWords struct{ *dictionary.Service }

func (d learnerWords) CheckWords(ctx context.Context, band int) ([]learner.CheckWord, error) {
	es, err := d.LevelWords(ctx, band)
	if err != nil {
		return nil, err
	}
	out := make([]learner.CheckWord, 0, len(es))
	for _, e := range es {
		w := learner.CheckWord{EntryID: e.ID, Text: e.Simplified}
		if len(e.Definitions) > 0 {
			w.Meaning = e.Definitions[0]
		}
		out = append(out, w)
	}
	return out, nil
}
