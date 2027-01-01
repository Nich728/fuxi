package learner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Nich728/fuxi/internal/jobs"
	"github.com/Nich728/fuxi/internal/learner/learnerdb"
)

// Profile is the learner level as the client sees it (GET /v1/learner/profile).
type Profile struct {
	Level  float64 `json:"level"`
	Vocab  int     `json:"vocab_estimate"`
	Bands  []Band  `json:"bands"`
	Source string  `json:"source"` // placement | manual | recomputed
	// PriorLevel and PriorSource are what the check or the hand-set level
	// said, so the client can show how reviews have moved it since.
	PriorLevel  float64   `json:"prior_level"`
	PriorSource string    `json:"prior_source"` // placement | manual
	PriorAt     time.Time `json:"prior_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Band is one HSK band's estimate.
type Band struct {
	Band         int     `json:"band"` // 1–6, 7 for HSK 7–9
	Estimate     float64 `json:"estimate"`
	AssumedKnown bool    `json:"assumed_known"`
}

// prior is the learner_profiles.prior column.
type prior struct {
	Estimates map[string]float64 `json:"estimates"`
	Weights   map[string]float64 `json:"weights"`
	Level     float64            `json:"level"`
	Source    string             `json:"source"`
	At        time.Time          `json:"at"`
}

func (p prior) arrays() (k, w Estimates) {
	for b := 1; b <= Bands; b++ {
		k[b-1], w[b-1] = p.Estimates[bandKey(b)], p.Weights[bandKey(b)]
	}
	return k, w
}

// DictBands is the part of internal/dictionary that learner uses.
type DictBands interface {
	// EntryBands returns the HSK band of each entry that has one.
	EntryBands(ctx context.Context, ids []int64) (map[int64]int, error)
	// BandSizes returns the number of words in each band.
	BandSizes(ctx context.Context) (map[int]int, error)
	// BandWords returns the words of the bands, one entry per word, most
	// frequent first (SYSTEM_DESIGN §9.10).
	BandWords(ctx context.Context, bands []int) ([]Word, error)
}

// Profile returns the user's level, or nil before a check or a hand-set level.
func (s *Service) Profile(ctx context.Context, userID uuid.UUID) (*Profile, error) {
	row, err := s.q.GetProfile(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load profile: %w", err)
	}
	return toProfile(row)
}

// SetLevel sets the level by hand (PRD V6): every band up to band is taken
// as mostly known, none above. Reviews keep adjusting it from there.
func (s *Service) SetLevel(ctx context.Context, userID uuid.UUID, band int) (*Profile, error) {
	if band < 1 || band > Bands {
		return nil, fmt.Errorf("%w: band must be 1 to %d", ErrInvalid, Bands)
	}
	k, w := manualPrior(band)
	return s.savePrior(ctx, userID, k, w, "manual")
}

// savePrior stores a new prior (from the check or a hand-set level) and the
// profile it gives once blended with the evidence so far.
func (s *Service) savePrior(ctx context.Context, userID uuid.UUID, k, w Estimates, source string) (*Profile, error) {
	sizes, err := s.bands.BandSizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("band sizes: %w", err)
	}
	p := prior{
		Estimates: map[string]float64{}, Weights: map[string]float64{},
		Level: score(k, sizes).Level, Source: source, At: s.clock.Now().UTC(),
	}
	for b := 1; b <= Bands; b++ {
		p.Estimates[bandKey(b)], p.Weights[bandKey(b)] = k[b-1], w[b-1]
	}
	return s.store(ctx, userID, p, source, sizes)
}

// Recompute re-scores every band from the prior and the evidence since
// (SYSTEM_DESIGN §9.7). A user without a level is left alone.
func (s *Service) Recompute(ctx context.Context, userID uuid.UUID) (*Profile, error) {
	row, err := s.q.GetProfile(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load profile: %w", err)
	}
	var p prior
	if err := json.Unmarshal(row.Prior, &p); err != nil {
		return nil, fmt.Errorf("decode prior: %w", err)
	}
	sizes, err := s.bands.BandSizes(ctx)
	if err != nil {
		return nil, fmt.Errorf("band sizes: %w", err)
	}
	return s.store(ctx, userID, p, "recomputed", sizes)
}

// store blends the prior with the user's evidence, scores it and saves the profile.
func (s *Service) store(ctx context.Context, userID uuid.UUID, p prior, source string, sizes map[int]int) (*Profile, error) {
	known, seen, err := s.evidence(ctx, userID)
	if err != nil {
		return nil, err
	}
	pk, pw := p.arrays()
	r := score(blend(pk, pw, known, seen), sizes)

	estimates := map[string]float64{}
	for b := 1; b <= Bands; b++ {
		estimates[bandKey(b)] = round2(r.Estimates[b-1])
	}
	est, err := json.Marshal(estimates)
	if err != nil {
		return nil, err
	}
	pr, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	assumed := make([]int16, len(r.AssumedBands))
	for i, b := range r.AssumedBands {
		assumed[i] = int16(b)
	}
	var level pgtype.Numeric
	if err := level.Scan(strconv.FormatFloat(r.Level, 'f', 1, 64)); err != nil {
		return nil, err
	}
	row, err := s.q.UpsertProfile(ctx, learnerdb.UpsertProfileParams{
		UserID: userID, BandEstimates: est, Prior: pr, AssumedKnownBands: assumed,
		VocabEstimate: int32(r.Vocab), Level: level, Source: source, UpdatedAt: s.clock.Now(),
	})
	if err != nil {
		return nil, fmt.Errorf("save profile: %w", err)
	}
	return toProfile(row)
}

// What a word's evidence says, for the recompute.
const (
	evidenceNone    = iota // a card still being learned: says nothing either way
	evidenceUnknown        // last rated Again, or an unknown row
	evidenceKnown
)

// cardEvidence is what one reviewed card says about its band (SYSTEM_DESIGN
// §9.7): known once stable, unknown when its last rating was Again, and
// nothing while it's still being learned. A young card isn't a sign the word
// is unknown; counting it as one sank every band under a few new cards.
func cardEvidence(c CardEvidence) int {
	switch {
	case c.known():
		return evidenceKnown
	case c.LastRating == 1:
		return evidenceUnknown
	default:
		return evidenceNone
	}
}

// evidence counts, per band, the words with direct evidence (card states,
// "I already know this" and review rows) and how many of them are known.
func (s *Service) evidence(ctx context.Context, userID uuid.UUID) (known, seen [Bands]int, err error) {
	status := map[int64]int{}
	cards, err := s.cards.RecognitionEvidence(ctx, userID, nil)
	if err != nil {
		return known, seen, fmt.Errorf("card evidence: %w", err)
	}
	for _, c := range cards {
		if e, ok := status[c.EntryID]; !ok || cardEvidence(c) > e {
			status[c.EntryID] = cardEvidence(c)
		}
	}
	rows, err := s.q.ListEvidenceRows(ctx, userID)
	if err != nil {
		return known, seen, fmt.Errorf("list evidence: %w", err)
	}
	for _, r := range rows {
		if _, ok := status[r.EntryID]; ok { // a card beats a row (SYSTEM_DESIGN §9.6)
			continue
		}
		status[r.EntryID] = evidenceUnknown
		if r.Status == Known {
			status[r.EntryID] = evidenceKnown
		}
	}
	ids := make([]int64, 0, len(status))
	for id, e := range status {
		if e != evidenceNone {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return known, seen, nil
	}
	bands, err := s.bands.EntryBands(ctx, ids)
	if err != nil {
		return known, seen, fmt.Errorf("entry bands: %w", err)
	}
	for _, id := range ids {
		b, ok := bands[id]
		if !ok || b < 1 || b > Bands {
			continue
		}
		seen[b-1]++
		if status[id] == evidenceKnown {
			known[b-1]++
		}
	}
	return known, seen, nil
}

func toProfile(row learnerdb.LearnerProfile) (*Profile, error) {
	var est map[string]float64
	if err := json.Unmarshal(row.BandEstimates, &est); err != nil {
		return nil, fmt.Errorf("decode band estimates: %w", err)
	}
	var p prior
	if err := json.Unmarshal(row.Prior, &p); err != nil {
		return nil, fmt.Errorf("decode prior: %w", err)
	}
	level, err := row.Level.Float64Value()
	if err != nil {
		return nil, fmt.Errorf("decode level: %w", err)
	}
	out := &Profile{
		Level: level.Float64, Vocab: int(row.VocabEstimate), Source: row.Source,
		PriorLevel: p.Level, PriorSource: p.Source, PriorAt: p.At, UpdatedAt: row.UpdatedAt,
	}
	for b := 1; b <= Bands; b++ {
		band := Band{Band: b, Estimate: est[bandKey(b)]}
		for _, a := range row.AssumedKnownBands {
			band.AssumedKnown = band.AssumedKnown || int(a) == b
		}
		out.Bands = append(out.Bands, band)
	}
	return out, nil
}

func round2(x float64) float64 { return float64(int(x*100+0.5)) / 100 }

// JobRecompute is the nightly re-scoring of one user's level (SYSTEM_DESIGN §9.7).
const JobRecompute = "learner.recompute"

// RecomputeJob runs JobRecompute for the job's user.
func (s *Service) RecomputeJob(ctx context.Context, j jobs.Job) (any, error) {
	p, err := s.Recompute(ctx, j.UserID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return map[string]any{"level": nil}, nil
	}
	return map[string]any{"level": p.Level, "vocab_estimate": p.Vocab}, nil
}

// Tick enqueues today's recompute for every user with a level. The dedupe
// key holds one per user per UTC day, so every later tick and a second
// worker add nothing. It returns how many users it looked at.
func (s *Service) Tick(ctx context.Context) (int, error) {
	users, err := s.q.ListProfileUsers(ctx)
	if err != nil {
		return 0, fmt.Errorf("list profiles: %w", err)
	}
	date := s.clock.Now().UTC().Format(time.DateOnly)
	for _, u := range users {
		if _, err := jobs.Enqueue(ctx, s.pool, s.clock, jobs.New{
			Kind: JobRecompute, UserID: u, Payload: map[string]string{"date": date},
			DedupeKey: JobRecompute + ":" + u.String() + ":" + date, MaxAttempts: 3,
		}); err != nil {
			return 0, err
		}
	}
	return len(users), nil
}

// RunScheduler calls Tick every hour until ctx is cancelled, so each level
// is re-scored once a day (SYSTEM_DESIGN §9.7). The same hourly tick closes
// checks left idle for a day (placement.abandon, §11).
func (s *Service) RunScheduler(ctx context.Context, log *slog.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if _, err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			log.Error("learner tick", "err", err)
		}
		s.runAbandon(ctx, log)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
