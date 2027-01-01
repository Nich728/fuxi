package learner

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Nich728/fuxi/internal/learner/learnerdb"
)

// ErrConflict is a request that doesn't fit the check's current step, such
// as a screen other than the one being shown.
var ErrConflict = errors.New("conflict")

// Words is the part of internal/dictionary the vocabulary check uses.
type Words interface {
	// CheckWords returns a band's words, one entry each, most frequent first.
	CheckWords(ctx context.Context, band int) ([]CheckWord, error)
}

// UseWords gives the service the dictionary words the check shows. The
// check's endpoints fail until it is set.
func (s *Service) UseWords(w Words) { s.words = &wordCache{src: w, bands: map[int]cachedBand{}} }

// wordCache keeps each band's words for an hour: every screen needs them,
// and they only change when the dictionary is imported again.
type wordCache struct {
	src   Words
	mu    sync.Mutex
	bands map[int]cachedBand
}

type cachedBand struct {
	words []CheckWord
	at    time.Time
}

func (s *Service) bandWords(ctx context.Context, band int) ([]CheckWord, error) {
	if s.words == nil {
		return nil, errors.New("learner: no dictionary words for the check")
	}
	c := s.words
	now := s.clock.Now()
	c.mu.Lock()
	b, ok := c.bands[band]
	c.mu.Unlock()
	if ok && now.Sub(b.at) < time.Hour {
		return b.words, nil
	}
	words, err := c.src.CheckWords(ctx, band)
	if err != nil {
		return nil, fmt.Errorf("band %d words: %w", band, err)
	}
	for i := range words {
		words[i].Meaning = firstSense(words[i].Meaning)
	}
	c.mu.Lock()
	c.bands[band] = cachedBand{words: words, at: now}
	c.mu.Unlock()
	return words, nil
}

// firstSense keeps a definition's first sense: "to love; affection" → "to love".
func firstSense(d string) string {
	if i := strings.Index(d, ";"); i > 0 {
		d = d[:i]
	}
	return strings.TrimSpace(d)
}

// PlacementView is what every check endpoint returns: the session and the
// one thing to show next (SYSTEM_DESIGN §9.8). A screen carries only slots
// and text, and a question only its text and options: neither says which
// words are made up or which option is right.
type PlacementView struct {
	Session PlacementSessionView `json:"session"`
	Step    PlacementStep        `json:"step"`
}

// PlacementSessionView is the session part of a PlacementView.
type PlacementSessionView struct {
	ID           uuid.UUID `json:"id"`
	Status       string    `json:"status"` // in_progress | completed | abandoned
	WordCap      int       `json:"word_cap"`
	ScreensTotal int       `json:"screens_total"`
	WordsShown   int       `json:"words_shown"`
}

// PlacementStep is a screen, a meaning question or the result.
type PlacementStep struct {
	Kind     string             `json:"kind"` // screen | question | result
	Screen   *PlacementScreen   `json:"screen,omitempty"`
	Question *PlacementQuestion `json:"question,omitempty"`
	Result   *CheckResult       `json:"result,omitempty"`
}

// PlacementScreen is five words to tap.
type PlacementScreen struct {
	N     int        `json:"n"`
	Band  int        `json:"band"`
	Words []SlotWord `json:"words"`
}

// SlotWord is one tile on a screen.
type SlotWord struct {
	Slot int    `json:"slot"`
	Text string `json:"text"`
}

// PlacementQuestion is a four-choice meaning question.
type PlacementQuestion struct {
	Seq     int      `json:"seq"`
	Text    string   `json:"text"`
	Options []string `json:"options"`
}

// CheckResult is the check's estimate (SYSTEM_DESIGN §9.4). Once the check
// is over it also reveals the made-up words shown and the ones tapped.
type CheckResult struct {
	Level      float64      `json:"level"`
	Rough      bool         `json:"rough"`
	Vocab      int          `json:"vocab_estimate"`
	Bands      []ResultBand `json:"bands"`
	KnownWords int          `json:"known_words"`
	Decoys     Decoys       `json:"decoys"`
	CanSharpen bool         `json:"can_sharpen"`
	Applied    *string      `json:"applied"`
}

// ResultBand is one band's share known after smoothing.
type ResultBand struct {
	Band   int     `json:"band"`
	Known  float64 `json:"known"`
	Tested bool    `json:"tested"`
}

// Decoys are the made-up words of a finished check.
type Decoys struct {
	Shown  []string `json:"shown"`
	Tapped []string `json:"tapped"`
}

// Check statuses and apply modes.
const (
	statusInProgress = "in_progress"
	statusCompleted  = "completed"
	statusAbandoned  = "abandoned"
	modeMarkKnown    = "mark_known"
	modeVerifyLater  = "verify_later"
)

// checkTx is one locked session inside a transaction.
type checkTx struct {
	q     *learnerdb.Queries
	sess  learnerdb.PlacementSession
	st    checkState
	items []item
	// done is set when this request finished the check, so the caller saves
	// the level once the transaction has committed.
	done *checkEstimate
}

// StartCheck starts a vocabulary check (POST /placement/sessions). id is
// client-generated, so a retried start returns the same check.
func (s *Service) StartCheck(ctx context.Context, userID, id uuid.UUID, selfReport string) (*PlacementView, error) {
	if id == uuid.Nil {
		return nil, fmt.Errorf("%w: id is required", ErrInvalid)
	}
	if _, ok := startBand[selfReport]; !ok {
		return nil, fmt.Errorf("%w: self_report must be never, lt_6m, 6_12m, 1_2y or gt_2y", ErrInvalid)
	}
	st := newState(selfReport, binary.BigEndian.Uint64(id[8:]))
	state, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sess, err := q.CreatePlacement(ctx, learnerdb.CreatePlacementParams{
			ID: id, UserID: userID, SelfReport: selfReport, WordCap: int16(st.Cap), State: state, Now: s.clock.Now(),
		})
		if errors.Is(err, pgx.ErrNoRows) { // a retry, or someone else's id
			_, err := q.GetPlacement(ctx, learnerdb.GetPlacementParams{ID: id, UserID: userID})
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: id is taken", ErrConflict)
			}
			return err
		}
		if err != nil {
			return fmt.Errorf("create check: %w", err)
		}
		return s.addScreen(ctx, &checkTx{q: q, sess: sess, st: st}, 1)
	})
	if err != nil {
		return nil, err
	}
	return s.CheckView(ctx, userID, id)
}

// CheckView returns a check as it stands (GET /placement/sessions/{id}).
func (s *Service) CheckView(ctx context.Context, userID, id uuid.UUID) (*PlacementView, error) {
	sess, err := s.q.GetPlacement(ctx, learnerdb.GetPlacementParams{ID: id, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load check: %w", err)
	}
	rows, err := s.q.ListPlacementItems(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("load check items: %w", err)
	}
	items, err := toItems(rows)
	if err != nil {
		return nil, err
	}
	var st checkState
	if err := json.Unmarshal(sess.State, &st); err != nil {
		return nil, fmt.Errorf("decode check state: %w", err)
	}
	return view(sess, st, items)
}

// SubmitScreen records which tiles of screen n were tapped. It then asks a
// meaning question, shows the next screen or finishes the check. Sending a
// screen again returns the check as it stands.
func (s *Service) SubmitScreen(ctx context.Context, userID, id uuid.UUID, n int, tapped []int) (*PlacementView, error) {
	taps := map[int]bool{}
	for _, slot := range tapped {
		if slot < 0 || slot >= screenSize || taps[slot] {
			return nil, fmt.Errorf("%w: tapped must be different slots from 0 to %d", ErrInvalid, screenSize-1)
		}
		taps[slot] = true
	}
	return s.inCheck(ctx, userID, id, func(c *checkTx) error {
		current := lastScreen(c.items)
		if n >= 1 && n < current || c.sess.Status != statusInProgress && n <= current {
			return nil // already answered: a retry
		}
		if n != current || c.sess.Status != statusInProgress {
			return fmt.Errorf("%w: screen %d isn't the one being shown", ErrConflict, n)
		}
		now := s.clock.Now()
		for i := range c.items {
			it := &c.items[i]
			if it.Screen != n || !it.shown() {
				continue
			}
			if it.Answer != "" {
				return nil // already answered: a retry
			}
			it.Answer = ansNotTapped
			if taps[it.Slot] {
				it.Answer = ansTapped
			}
			if err := c.q.AnswerPlacementItem(ctx, learnerdb.AnswerPlacementItemParams{
				Answer: &it.Answer, AnsweredAt: now, SessionID: id, Seq: int16(it.Seq),
			}); err != nil {
				return fmt.Errorf("record taps: %w", err)
			}
		}
		words, err := s.bandWords(ctx, c.st.Band)
		if err != nil {
			return err
		}
		if q := question(c.st, c.items, n, words); q != nil {
			if err := insertItems(ctx, c.q, id, *q); err != nil {
				return err
			}
			return s.save(ctx, c) // marks the check active
		}
		return s.afterScreen(ctx, c, n)
	})
}

// AnswerQuestion records a meaning question's answer. A nil choice is "Not
// sure" and counts as wrong. A made-up word's answer is recorded but ignored.
func (s *Service) AnswerQuestion(ctx context.Context, userID, id uuid.UUID, seq int, choice *int) (*PlacementView, error) {
	if choice != nil && (*choice < 0 || *choice > 3) {
		return nil, fmt.Errorf("%w: choice must be 0 to 3, or null for not sure", ErrInvalid)
	}
	return s.inCheck(ctx, userID, id, func(c *checkTx) error {
		var q *item
		for i := range c.items {
			if c.items[i].Seq == seq && c.items[i].Kind == kindQuestion {
				q = &c.items[i]
			}
		}
		if q == nil {
			return ErrNotFound
		}
		if q.Answer != "" || c.sess.Status != statusInProgress {
			return nil // already answered: a retry
		}
		q.Answer = ansWrong
		if choice != nil && *choice == q.Key {
			q.Answer = ansCorrect
		}
		if err := c.q.AnswerPlacementItem(ctx, learnerdb.AnswerPlacementItemParams{
			Answer: &q.Answer, AnsweredAt: s.clock.Now(), SessionID: id, Seq: int16(seq),
		}); err != nil {
			return fmt.Errorf("record answer: %w", err)
		}
		return s.afterScreen(ctx, c, q.Screen)
	})
}

// FinishCheck is "Finish now": the check stops and scores what was answered.
func (s *Service) FinishCheck(ctx context.Context, userID, id uuid.UUID) (*PlacementView, error) {
	return s.inCheck(ctx, userID, id, func(c *checkTx) error {
		if c.sess.Status != statusInProgress {
			return nil
		}
		return s.complete(ctx, c, statusCompleted)
	})
}

// SharpenCheck is "Sharpen my estimate" (§9.3 step 8): the same check goes
// on for up to 30 more words, with 10 answers needed per band.
func (s *Service) SharpenCheck(ctx context.Context, userID, id uuid.UUID) (*PlacementView, error) {
	return s.inCheck(ctx, userID, id, func(c *checkTx) error {
		if c.st.Sharpened && c.sess.Status == statusInProgress {
			return nil // a retry
		}
		if c.sess.Status != statusCompleted || c.st.Sharpened || c.sess.Applied != nil {
			return fmt.Errorf("%w: this check can't be sharpened", ErrConflict)
		}
		c.st.Cap, c.st.Need, c.st.Sharpened = sharpenCap, sharpenNeed, true
		c.sess.Status, c.sess.Result, c.sess.FinishedAt = statusInProgress, nil, nil
		if pending(c.items) {
			return s.save(ctx, c) // finished mid-screen: carry on with that screen
		}
		return s.addScreen(ctx, c, lastScreen(c.items)+1)
	})
}

// ApplyCheck stores the check's answers as word knowledge (SYSTEM_DESIGN
// §9.5). The level itself was saved when the check finished. Verify later
// (seeded review cards) isn't built yet.
func (s *Service) ApplyCheck(ctx context.Context, userID, id uuid.UUID, mode string) (*PlacementView, error) {
	switch mode {
	case modeMarkKnown:
	case modeVerifyLater:
		return nil, fmt.Errorf("%w: verify_later isn't available yet", ErrInvalid)
	default:
		return nil, fmt.Errorf("%w: mode must be mark_known", ErrInvalid)
	}
	return s.inCheck(ctx, userID, id, func(c *checkTx) error {
		if c.sess.Applied != nil {
			return nil
		}
		if c.sess.Status == statusInProgress {
			return fmt.Errorf("%w: the check isn't finished", ErrConflict)
		}
		now := s.clock.Now()
		for _, w := range answeredWords(c.items) {
			if err := c.q.UpsertPlacementKnowledge(ctx, learnerdb.UpsertPlacementKnowledgeParams{
				ID: KnowledgeID(userID, w.entryID), UserID: userID, EntryID: w.entryID,
				Status: w.status, Confidence: w.confidence, FieldHlc: s.hlc.Stamp("status"), UpdatedAt: now,
			}); err != nil {
				return fmt.Errorf("save word knowledge: %w", err)
			}
		}
		c.sess.Applied = &mode
		return s.save(ctx, c)
	})
}

// JobAbandon is the hourly sweep of idle checks (SYSTEM_DESIGN §11).
const JobAbandon = "placement.abandon"

// abandonAfter is how long a check can sit unanswered before it is scored
// from the screens answered and closed.
const abandonAfter = 24 * time.Hour

// AbandonIdle closes every check nobody has answered for 24 hours, scoring
// what was answered. It returns how many it closed.
func (s *Service) AbandonIdle(ctx context.Context) (int, error) {
	idle, err := s.q.IdlePlacements(ctx, s.clock.Now().Add(-abandonAfter))
	if err != nil {
		return 0, fmt.Errorf("list idle checks: %w", err)
	}
	n := 0
	for _, c := range idle {
		_, err := s.inCheck(ctx, c.UserID, c.ID, func(c *checkTx) error {
			if c.sess.Status != statusInProgress || s.clock.Now().Sub(c.sess.UpdatedAt) < abandonAfter {
				return nil // answered since the list was read
			}
			n++
			return s.complete(ctx, c, statusAbandoned)
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// inCheck runs fn on the locked session, then returns the check as it stands.
// When fn finished the check, the level is saved after the commit.
func (s *Service) inCheck(ctx context.Context, userID, id uuid.UUID, fn func(*checkTx) error) (*PlacementView, error) {
	var done *checkEstimate
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		sess, err := q.LockPlacement(ctx, learnerdb.LockPlacementParams{ID: id, UserID: userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock check: %w", err)
		}
		c := &checkTx{q: q, sess: sess}
		if err := json.Unmarshal(sess.State, &c.st); err != nil {
			return fmt.Errorf("decode check state: %w", err)
		}
		rows, err := q.ListPlacementItems(ctx, id)
		if err != nil {
			return fmt.Errorf("load check items: %w", err)
		}
		if c.items, err = toItems(rows); err != nil {
			return err
		}
		if err := fn(c); err != nil {
			return err
		}
		done = c.done
		return nil
	})
	if err != nil {
		return nil, err
	}
	if done != nil && done.Answered > 0 {
		if _, err := s.savePrior(ctx, userID, done.K, done.Weights, "placement"); err != nil {
			return nil, err
		}
	}
	return s.CheckView(ctx, userID, id)
}

// afterScreen moves the band and either shows screen n+1 or finishes.
func (s *Service) afterScreen(ctx context.Context, c *checkTx, n int) error {
	st, done := advance(c.st, c.items)
	c.st = st
	if done {
		return s.complete(ctx, c, statusCompleted)
	}
	return s.addScreen(ctx, c, n+1)
}

// addScreen inserts screen n from the current band and saves the session.
func (s *Service) addScreen(ctx context.Context, c *checkTx, n int) error {
	words, err := s.bandWords(ctx, c.st.Band)
	if err != nil {
		return err
	}
	pseudos, err := s.pseudoWords(ctx, c.q, c.sess.UserID, c.st.Band)
	if err != nil {
		return err
	}
	screen := newScreen(c.st, c.items, n, words, pseudos)
	if len(screen) == 0 {
		return s.complete(ctx, c, statusCompleted) // the band has nothing left to show
	}
	if err := insertItems(ctx, c.q, c.sess.ID, screen...); err != nil {
		return err
	}
	c.items = append(c.items, screen...)
	return s.save(ctx, c)
}

// pseudoWords returns the band's made-up words this user hasn't seen in any
// check, or all of them once every one has been shown.
func (s *Service) pseudoWords(ctx context.Context, q *learnerdb.Queries, userID uuid.UUID, band int) ([]pseudoWord, error) {
	rows, err := q.UnseenPseudoWords(ctx, learnerdb.UnseenPseudoWordsParams{Band: int16(band), UserID: userID})
	if err != nil {
		return nil, fmt.Errorf("made-up words: %w", err)
	}
	out := make([]pseudoWord, 0, len(rows))
	for _, r := range rows {
		out = append(out, pseudoWord{ID: int(r.ID), Text: r.Text})
	}
	if len(out) > 0 {
		return out, nil
	}
	all, err := q.BandPseudoWords(ctx, int16(band))
	if err != nil {
		return nil, fmt.Errorf("made-up words: %w", err)
	}
	for _, r := range all {
		out = append(out, pseudoWord{ID: int(r.ID), Text: r.Text})
	}
	return out, nil
}

// complete scores the check and closes it with the given status.
func (s *Service) complete(ctx context.Context, c *checkTx, status string) error {
	sizes, err := s.bands.BandSizes(ctx)
	if err != nil {
		return fmt.Errorf("band sizes: %w", err)
	}
	e := estimate(c.items)
	r := score(e.K, sizes)
	t, _, _ := tallies(c.items)
	res := CheckResult{Level: r.Level, Rough: e.Answered < roughBelow, Vocab: r.Vocab, Decoys: Decoys{Shown: []string{}, Tapped: []string{}}}
	for b := 1; b <= Bands; b++ {
		res.Bands = append(res.Bands, ResultBand{Band: b, Known: round2(r.Estimates[b-1]), Tested: e.Tested[b-1]})
		res.KnownWords += t[b-1].known
	}
	for _, it := range c.items {
		if it.Kind == kindPseudo && it.Answer != "" {
			res.Decoys.Shown = append(res.Decoys.Shown, it.Text)
			if it.Answer == ansTapped {
				res.Decoys.Tapped = append(res.Decoys.Tapped, it.Text)
			}
		}
	}
	if c.sess.Result, err = json.Marshal(res); err != nil {
		return err
	}
	now := s.clock.Now()
	c.sess.Status, c.sess.FinishedAt, c.done = status, &now, &e
	return s.save(ctx, c)
}

func (s *Service) save(ctx context.Context, c *checkTx) error {
	state, err := json.Marshal(c.st)
	if err != nil {
		return err
	}
	if err := c.q.UpdatePlacement(ctx, learnerdb.UpdatePlacementParams{
		Status: c.sess.Status, WordCap: int16(c.st.Cap), State: state, Result: c.sess.Result,
		Applied: c.sess.Applied, UpdatedAt: s.clock.Now(), FinishedAt: c.sess.FinishedAt,
		ID: c.sess.ID, UserID: c.sess.UserID,
	}); err != nil {
		return fmt.Errorf("save check: %w", err)
	}
	return nil
}

// pending reports whether the latest screen or a question is unanswered.
func pending(items []item) bool {
	for _, it := range items {
		if it.Answer == "" {
			return true
		}
	}
	return false
}

// wordAnswer is what the check says about one word (SYSTEM_DESIGN §9.5).
type wordAnswer struct {
	entryID    int64
	status     string
	confidence float32
}

// answeredWords turns the check's answers into word knowledge: tapped and
// not contradicted is known (0.8); not tapped is unknown, with low confidence
// since cautious learners skip words they know (0.5); a failed meaning
// question is unknown (0.9).
func answeredWords(items []item) []wordAnswer {
	failed := map[int]bool{}
	for _, it := range items {
		if it.Kind == kindQuestion && it.Answer == ansWrong {
			failed[it.About] = true
		}
	}
	var out []wordAnswer
	for _, it := range items {
		if it.Kind != kindWord || it.Answer == "" {
			continue
		}
		switch {
		case failed[it.Seq]:
			out = append(out, wordAnswer{it.EntryID, "unknown", 0.9})
		case it.Answer == ansTapped:
			out = append(out, wordAnswer{it.EntryID, Known, 0.8})
		default:
			out = append(out, wordAnswer{it.EntryID, "unknown", 0.5})
		}
	}
	return out
}

// view builds what the client sees.
func view(sess learnerdb.PlacementSession, st checkState, items []item) (*PlacementView, error) {
	v := &PlacementView{Session: PlacementSessionView{
		ID: sess.ID, Status: sess.Status, WordCap: st.Cap, ScreensTotal: st.Cap / screenSize,
	}}
	for _, it := range items {
		if it.shown() && it.Answer != "" {
			v.Session.WordsShown++
		}
	}
	if sess.Status != statusInProgress {
		var r CheckResult
		if err := json.Unmarshal(sess.Result, &r); err != nil {
			return nil, fmt.Errorf("decode check result: %w", err)
		}
		r.Applied = sess.Applied
		r.CanSharpen = sess.Status == statusCompleted && !st.Sharpened && sess.Applied == nil
		v.Step = PlacementStep{Kind: "result", Result: &r}
		return v, nil
	}
	for _, it := range items {
		if it.Kind == kindQuestion && it.Answer == "" {
			v.Step = PlacementStep{Kind: "question", Question: &PlacementQuestion{Seq: it.Seq, Text: it.Text, Options: it.Options}}
			return v, nil
		}
	}
	n := lastScreen(items)
	screen := &PlacementScreen{N: n, Words: []SlotWord{}}
	for _, it := range items {
		if it.Screen == n && it.shown() {
			screen.Band = it.Band
			screen.Words = append(screen.Words, SlotWord{Slot: it.Slot, Text: it.Text})
		}
	}
	sortSlots(screen.Words)
	v.Step = PlacementStep{Kind: "screen", Screen: screen}
	return v, nil
}

func sortSlots(ws []SlotWord) {
	for i := 1; i < len(ws); i++ {
		for j := i; j > 0 && ws[j].Slot < ws[j-1].Slot; j-- {
			ws[j], ws[j-1] = ws[j-1], ws[j]
		}
	}
}

// questionOptions is placement_items.options for a meaning question.
type questionOptions struct {
	About   int      `json:"about"`
	Options []string `json:"options"`
	Key     int      `json:"key"`
}

func toItems(rows []learnerdb.PlacementItem) ([]item, error) {
	out := make([]item, len(rows))
	for i, r := range rows {
		it := item{Seq: int(r.Seq), Screen: int(r.Screen), Slot: -1, Kind: r.Kind, Band: int(r.Band), Text: r.Text}
		if r.Slot != nil {
			it.Slot = int(*r.Slot)
		}
		if r.EntryID != nil {
			it.EntryID = *r.EntryID
		}
		if r.PseudoID != nil {
			it.PseudoID = int(*r.PseudoID)
		}
		if r.Answer != nil {
			it.Answer = *r.Answer
		}
		if r.Options != nil {
			var o questionOptions
			if err := json.Unmarshal(r.Options, &o); err != nil {
				return nil, fmt.Errorf("decode question: %w", err)
			}
			it.About, it.Options, it.Key = o.About, o.Options, o.Key
		}
		out[i] = it
	}
	return out, nil
}

func insertItems(ctx context.Context, q *learnerdb.Queries, sessionID uuid.UUID, items ...item) error {
	for _, it := range items {
		p := learnerdb.InsertPlacementItemParams{
			SessionID: sessionID, Seq: int16(it.Seq), Screen: int16(it.Screen), Kind: it.Kind, Band: int16(it.Band), Text: it.Text,
		}
		if it.Slot >= 0 {
			slot := int16(it.Slot)
			p.Slot = &slot
		}
		if it.EntryID != 0 {
			p.EntryID = &it.EntryID
		}
		if it.PseudoID != 0 {
			id := int32(it.PseudoID)
			p.PseudoID = &id
		}
		if it.Kind == kindQuestion {
			o, err := json.Marshal(questionOptions{About: it.About, Options: it.Options, Key: it.Key})
			if err != nil {
				return err
			}
			p.Options = o
		}
		if err := q.InsertPlacementItem(ctx, p); err != nil {
			return fmt.Errorf("insert check item: %w", err)
		}
	}
	return nil
}

// runAbandon logs the hourly sweep of idle checks.
func (s *Service) runAbandon(ctx context.Context, log *slog.Logger) {
	if n, err := s.AbandonIdle(ctx); err != nil && ctx.Err() == nil {
		log.Error("abandon idle checks", "err", err)
	} else if n > 0 {
		log.Info("abandoned idle checks", "count", n)
	}
}
