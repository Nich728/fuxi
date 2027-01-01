package learner

import (
	"math"
	"math/rand/v2"
	"slices"
)

// The vocabulary check's procedure (SYSTEM_DESIGN §9.3) and scoring (§9.4).
// Everything in this file is pure: it works on the items shown so far, so
// the simulation test (§9.9) runs the same code as the API.

const (
	screenSize      = 5    // words per screen
	defaultCap      = 30   // words shown in a check (6 screens)
	sharpenCap      = 60   // after "Sharpen my estimate"
	defaultNeed     = 6    // answers per band before it can mark the boundary
	sharpenNeed     = 10   // the same after sharpening
	upShare         = 0.8  // a band's corrected share from which the check moves up
	downShare       = 0.4  // and down
	askShare        = 0.3  // chance a tapped word gets a meaning question
	minDecoys       = 3    // made-up words needed before their tap rate is trusted
	priorFalseAlarm = 0.05 // the tap rate assumed until then
	maxFalseAlarm   = 0.9
	roughBelow      = 15 // fewer real words answered than this is a rough estimate
	minWeight       = 5  // a band's prior weight: words shown in it, within 5–20 (§9.7)
	maxWeight       = 20
)

// Item kinds and answers, as stored in placement_items.
const (
	kindWord     = "word"
	kindPseudo   = "pseudo"
	kindQuestion = "meaning_check"

	ansTapped    = "tapped"
	ansNotTapped = "not_tapped"
	ansCorrect   = "correct"
	ansWrong     = "wrong"
)

// startBand maps the "how long have you been studying" answer to the first
// band shown (§9.3 step 1).
var startBand = map[string]int{"never": 1, "lt_6m": 1, "6_12m": 2, "1_2y": 3, "gt_2y": 4}

// checkState is placement_sessions.state: what the next screen needs beyond
// the items themselves.
type checkState struct {
	Band int    `json:"band"` // band of the next screen
	Seed uint64 `json:"seed"`
	Cap  int    `json:"cap"`  // words shown before the check stops
	Need int    `json:"need"` // answers per band to mark the boundary
	// DecoyParity picks the screens that carry a made-up word: those whose
	// number has this parity. That makes it every other screen, never two
	// in a row, starting on screen 1 or 2.
	DecoyParity int  `json:"decoy_parity"`
	Sharpened   bool `json:"sharpened"`
}

func newState(selfReport string, seed uint64) checkState {
	return checkState{Band: startBand[selfReport], Seed: seed, Cap: defaultCap, Need: defaultNeed, DecoyParity: int(seed % 2)}
}

// item is one placement_items row.
type item struct {
	Seq      int
	Screen   int
	Slot     int // -1 for a meaning question
	Kind     string
	EntryID  int64
	PseudoID int
	Band     int
	Text     string
	About    int // meaning question: the seq of the item it asks about
	Options  []string
	Key      int    // meaning question: the right option, -1 for a made-up word
	Answer   string // "" until answered
}

// CheckWord is a real word the check can show, with its first meaning.
type CheckWord struct {
	EntryID int64
	Text    string
	Meaning string
}

// pseudoWord is a made-up word a screen can show.
type pseudoWord struct {
	ID   int
	Text string
}

func (it item) shown() bool { return it.Kind == kindWord || it.Kind == kindPseudo }

// lastScreen is the number of the latest screen, 0 before the first.
func lastScreen(items []item) int {
	n := 0
	for _, it := range items {
		n = max(n, it.Screen)
	}
	return n
}

func nextSeq(items []item) int {
	n := 0
	for _, it := range items {
		n = max(n, it.Seq)
	}
	return n + 1
}

// rngFor returns the random source for one step of one screen, so a check
// is the same every time it is replayed from its seed.
func rngFor(st checkState, screen, step int) *rand.Rand {
	return rand.New(rand.NewPCG(st.Seed, uint64(screen)<<8|uint64(step)))
}

// newScreen builds screen n: five words from the current band in random
// slots, one of them a made-up word on every other screen (§9.3 step 2).
// words is the band's words, most frequent first; it is sampled across
// frequency quartiles so a screen doesn't show only the easiest words.
// Words and made-up words already in the check are never shown again.
func newScreen(st checkState, items []item, n int, words []CheckWord, pseudos []pseudoWord) []item {
	rng := rngFor(st, n, 0)
	usedEntry, usedPseudo := map[int64]bool{}, map[int]bool{}
	for _, it := range items {
		if it.Kind == kindWord {
			usedEntry[it.EntryID] = true
		}
		if it.Kind == kindPseudo {
			usedPseudo[it.PseudoID] = true
		}
	}
	var fresh []pseudoWord
	for _, p := range pseudos {
		if !usedPseudo[p.ID] {
			fresh = append(fresh, p)
		}
	}
	decoy := n%2 == st.DecoyParity && len(fresh) > 0

	slots := rng.Perm(screenSize)
	seq := nextSeq(items)
	var out []item
	if decoy {
		p := fresh[rng.IntN(len(fresh))]
		out = append(out, item{Seq: seq, Screen: n, Slot: slots[0], Kind: kindPseudo, PseudoID: p.ID, Band: st.Band, Text: p.Text})
		seq++
	}
	quartile := len(words)/4 + 1
	for q := rng.IntN(4); len(out) < screenSize; q = (q + 1) % 4 {
		w, ok := pick(rng, words, q*quartile, min((q+1)*quartile, len(words)), usedEntry)
		if !ok {
			if w, ok = pick(rng, words, 0, len(words), usedEntry); !ok {
				break // the band has run out of words
			}
		}
		usedEntry[w.EntryID] = true
		out = append(out, item{Seq: seq, Screen: n, Slot: slots[len(out)], Kind: kindWord, EntryID: w.EntryID, Band: st.Band, Text: w.Text})
		seq++
	}
	if len(out) < screenSize {
		return nil // the band has run out of words: the check stops here
	}
	return out
}

// pick returns a random unused word from words[lo:hi].
func pick(rng *rand.Rand, words []CheckWord, lo, hi int, used map[int64]bool) (CheckWord, bool) {
	if lo >= hi {
		return CheckWord{}, false
	}
	start := lo + rng.IntN(hi-lo)
	for i := range hi - lo {
		w := words[lo+(start-lo+i)%(hi-lo)]
		if !used[w.EntryID] {
			return w, true
		}
	}
	return CheckWord{}, false
}

// question picks at most one meaning question for screen n, from its tapped
// items (§9.3 step 4): each with probability 0.3, and always one in a band
// that hasn't had one yet. A made-up word gets four made-up meanings and its
// answer is ignored; it is there so a question never gives a word away.
func question(st checkState, items []item, n int, words []CheckWord) *item {
	rng := rngFor(st, n, 1)
	var tapped, rolled []item
	asked := false
	for _, it := range items {
		if it.Screen == n && it.shown() && it.Answer == ansTapped {
			tapped = append(tapped, it)
			if rng.Float64() < askShare {
				rolled = append(rolled, it)
			}
		}
		if it.Kind == kindQuestion && it.Band == st.Band {
			asked = true
		}
	}
	if len(rolled) == 0 && !asked {
		for _, it := range tapped {
			if it.Kind == kindWord {
				rolled = append(rolled, it)
			}
		}
	}
	if len(rolled) == 0 {
		return nil
	}
	about := rolled[rng.IntN(len(rolled))]

	meaning := ""
	for _, w := range words {
		if w.EntryID == about.EntryID {
			meaning = w.Meaning
		}
	}
	options := distractors(rng, words, about.EntryID, meaning, 4)
	key := -1
	if about.Kind == kindWord && meaning != "" {
		options = distractors(rng, words, about.EntryID, meaning, 3)
		key = rng.IntN(len(options) + 1)
		options = slices.Insert(options, key, meaning)
	}
	return &item{
		Seq: nextSeq(items), Screen: n, Slot: -1, Kind: kindQuestion, EntryID: about.EntryID, PseudoID: about.PseudoID,
		Band: about.Band, Text: about.Text, About: about.Seq, Options: options, Key: key,
	}
}

// distractors returns n different meanings of other words in the band.
func distractors(rng *rand.Rand, words []CheckWord, not int64, meaning string, n int) []string {
	seen := map[string]bool{meaning: true}
	var out []string
	for _, i := range rng.Perm(len(words)) {
		w := words[i]
		if w.EntryID == not || w.Meaning == "" || seen[w.Meaning] {
			continue
		}
		seen[w.Meaning] = true
		out = append(out, w.Meaning)
		if len(out) == n {
			break
		}
	}
	return out
}

// tally is one band's real words answered and how many scored 1.
type tally struct{ n, known int }

// tallies scores every answered real word (§9.3 step 5): tapped and not
// contradicted by its meaning question is 1, anything else 0. It also counts
// the made-up words shown and tapped.
func tallies(items []item) (t [Bands]tally, decoysShown, decoysTapped int) {
	failed := map[int]bool{}
	for _, it := range items {
		if it.Kind == kindQuestion && it.Answer == ansWrong {
			failed[it.About] = true
		}
	}
	for _, it := range items {
		if it.Answer != ansTapped && it.Answer != ansNotTapped {
			continue
		}
		switch it.Kind {
		case kindPseudo:
			decoysShown++
			if it.Answer == ansTapped {
				decoysTapped++
			}
		case kindWord:
			t[it.Band-1].n++
			if it.Answer == ansTapped && !failed[it.Seq] {
				t[it.Band-1].known++
			}
		}
	}
	return t, decoysShown, decoysTapped
}

// falseAlarm is the share of made-up words tapped, the over-claiming rate
// (§9.4). Below three shown it is the prior 5%.
func falseAlarm(shown, tapped int) float64 {
	if shown < minDecoys {
		return priorFalseAlarm
	}
	return math.Min(float64(tapped)/float64(shown), maxFalseAlarm)
}

// corrected is a band's share known, corrected for guessing:
// max(0, (h − f) / (1 − f)).
func corrected(t tally, f float64) float64 {
	if t.n == 0 {
		return 0
	}
	h := float64(t.known) / float64(t.n)
	return math.Max(0, (h-f)/(1-f))
}

// advance runs after a screen and its question are answered (§9.3 steps 6
// and 7): it moves the band and reports whether the check should stop.
func advance(st checkState, items []item) (checkState, bool) {
	t, shown, tapped := tallies(items)
	f := falseAlarm(shown, tapped)
	if k := corrected(t[st.Band-1], f); k >= upShare && st.Band < Bands {
		st.Band++
	} else if k <= downShare && st.Band > 1 {
		st.Band--
	}
	words := 0
	for _, it := range items {
		if it.shown() {
			words++
		}
	}
	return st, words >= st.Cap || boundary(t, f, st.Need)
}

// boundary reports whether the check has found the learner's edge: a band
// with enough answers at 0.7 or more next to one with enough below, or the
// top band passed, or the bottom band failed.
func boundary(t [Bands]tally, f float64, need int) bool {
	solid := func(b int) bool { return corrected(t[b-1], f) >= solidShare }
	enough := func(b int) bool { return t[b-1].n >= need }
	if enough(1) && !solid(1) || enough(Bands) && solid(Bands) {
		return true
	}
	for b := 1; b < Bands; b++ {
		if enough(b) && solid(b) && enough(b+1) && !solid(b+1) {
			return true
		}
	}
	return false
}

// checkEstimate is the check's raw result: per-band shares before smoothing,
// with the prior weight each deserves (§9.4, §9.7).
type checkEstimate struct {
	K        Estimates
	Weights  Estimates
	Tested   [Bands]bool
	Answered int // real words answered
}

// estimate scores the check (§9.4). Untested bands below the lowest tested
// one get max(k, 0.9); above the highest, min(k, 0.1). score() then smooths
// them so a harder band never beats an easier one.
func estimate(items []item) checkEstimate {
	t, shown, tapped := tallies(items)
	f := falseAlarm(shown, tapped)
	var e checkEstimate
	lo, hi := 0, 0
	for b := 1; b <= Bands; b++ {
		e.Weights[b-1] = minWeight
		if t[b-1].n == 0 {
			continue
		}
		e.Tested[b-1] = true
		e.K[b-1] = corrected(t[b-1], f)
		e.Weights[b-1] = float64(min(max(t[b-1].n, minWeight), maxWeight))
		e.Answered += t[b-1].n
		if lo == 0 {
			lo = b
		}
		hi = b
	}
	if lo == 0 {
		return e // nothing answered: nothing known
	}
	for b := 1; b < lo; b++ {
		e.K[b-1] = math.Max(e.K[lo-1], assumedShare)
	}
	for b := hi + 1; b <= Bands; b++ {
		e.K[b-1] = math.Min(e.K[hi-1], 0.1)
	}
	for b := lo + 1; b < hi; b++ { // a band skipped between two tested ones
		if !e.Tested[b-1] {
			e.K[b-1] = e.K[b-2]
		}
	}
	return e
}
