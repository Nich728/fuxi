package learner

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
)

// The HSK 3.0 band sizes (distinct words) of the imported dictionary.
var simSizes = map[int]int{1: 300, 2: 197, 3: 491, 4: 990, 5: 1579, 6: 1777, 7: 5560}

// simBank is a dictionary and pseudo-word bank shaped like the real one.
func simBank() (map[int][]CheckWord, map[int][]pseudoWord) {
	words, pseudos := map[int][]CheckWord{}, map[int][]pseudoWord{}
	id := int64(0)
	for b := 1; b <= Bands; b++ {
		for i := range simSizes[b] {
			id++
			words[b] = append(words[b], CheckWord{EntryID: id, Text: fmt.Sprintf("w%d", id), Meaning: fmt.Sprintf("meaning %d.%d", b, i)})
		}
		for i := range 55 {
			pseudos[b] = append(pseudos[b], pseudoWord{ID: b*100 + i, Text: fmt.Sprintf("p%d.%d", b, i)})
		}
	}
	return words, pseudos
}

// simLearner is a synthetic learner (SYSTEM_DESIGN §9.9): the chance of
// knowing a word in each band, and how they tap.
type simLearner struct {
	p         Estimates
	overclaim float64 // taps this share of words they don't know, made-up ones included
	skip      float64 // skips this share of words they know
	decoyTap  float64 // taps this share of made-up words anyway
}

// curve is a learner who knows almost everything below center and little above.
func curve(center float64) Estimates {
	var p Estimates
	for b := range p {
		p[b] = 1 / (1 + math.Exp((float64(b+1)-center)/0.45))
	}
	return p
}

// runCheck plays one check the way the API does: screens, meaning questions,
// advance, until it stops. sharpen continues the same check to 60 words.
func runCheck(rng *rand.Rand, l simLearner, selfReport string, seed uint64, sharpen bool,
	words map[int][]CheckWord, pseudos map[int][]pseudoWord) (checkEstimate, []item) {
	st := newState(selfReport, seed)
	var items []item
	known := map[int64]bool{}
	play := func() {
		for done := false; !done; {
			n := lastScreen(items) + 1
			screen := newScreen(st, items, n, words[st.Band], pseudos[st.Band])
			for i := range screen {
				it := &screen[i]
				tap := false
				if it.Kind == kindPseudo {
					tap = rng.Float64() < l.overclaim || rng.Float64() < l.decoyTap
				} else {
					known[it.EntryID] = rng.Float64() < l.p[it.Band-1]
					if known[it.EntryID] {
						tap = rng.Float64() >= l.skip
					} else {
						tap = rng.Float64() < l.overclaim
					}
				}
				it.Answer = ansNotTapped
				if tap {
					it.Answer = ansTapped
				}
			}
			items = append(items, screen...)
			if q := question(st, items, n, words[st.Band]); q != nil {
				q.Answer = ansWrong
				if q.Key >= 0 && (known[q.EntryID] || rng.IntN(4) == 0) {
					q.Answer = ansCorrect
				}
				items = append(items, *q)
			}
			st, done = advance(st, items)
		}
	}
	play()
	if sharpen {
		st.Cap, st.Need, st.Sharpened = sharpenCap, sharpenNeed, true
		if _, done := advance(st, items); !done || countShown(items) < sharpenCap {
			play()
		}
	}
	return estimate(items), items
}

func countShown(items []item) int {
	n := 0
	for _, it := range items {
		if it.shown() {
			n++
		}
	}
	return n
}

// selfReportFor is what a learner at this level might say about how long
// they've studied: roughly right, sometimes a band off either way.
func selfReportFor(rng *rand.Rand, level float64) string {
	b := min(max(int(level)+rng.IntN(3)-1, 1), 4)
	return [...]string{"never", "6_12m", "1_2y", "gt_2y"}[b-1]
}

type simStats struct {
	within, over, runs, maxWords, maxDecoys int
}

func simulate(t *testing.T, l func(center float64) simLearner, sharpen bool, runs int) simStats {
	t.Helper()
	words, pseudos := simBank()
	var s simStats
	for run := range runs {
		rng := rand.New(rand.NewPCG(uint64(run), 9))
		center := 1 + rng.Float64()*6.5
		learner := l(center)
		truth := score(learner.p, simSizes).Level
		e, items := runCheck(rng, learner, selfReportFor(rng, truth), uint64(run)*7919+1, sharpen, words, pseudos)
		got := score(e.K, simSizes).Level
		s.runs++
		if math.Abs(got-truth) <= 0.5 {
			s.within++
		}
		if got-truth > 0.5 {
			s.over++
		}
		s.maxWords = max(s.maxWords, countShown(items))
		checkDecoys(t, items)
		_, shown, _ := tallies(items)
		s.maxDecoys = max(s.maxDecoys, shown)
	}
	return s
}

// checkDecoys fails the test if a check shows more than one made-up word on a
// screen, or made-up words on two screens in a row.
func checkDecoys(t *testing.T, items []item) {
	t.Helper()
	per := map[int]int{}
	for _, it := range items {
		if it.Kind == kindPseudo {
			per[it.Screen]++
		}
	}
	for screen, n := range per {
		if n > 1 {
			t.Fatalf("screen %d shows %d made-up words", screen, n)
		}
		if per[screen+1] > 0 {
			t.Fatalf("made-up words on screens %d and %d in a row", screen, screen+1)
		}
	}
}

// TestPlacementSimulation runs the real procedure against synthetic learners
// (SYSTEM_DESIGN §9.9) and checks accuracy, the safe direction for cautious
// learners, the check's length and how often made-up words appear.
func TestPlacementSimulation(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation")
	}
	const runs = 1000
	honest := func(c float64) simLearner { return simLearner{p: curve(c), decoyTap: 0.03} }
	over := func(c float64) simLearner { return simLearner{p: curve(c), overclaim: 0.3, decoyTap: 0.03} }
	cautious := func(c float64) simLearner { return simLearner{p: curve(c), skip: 0.25, decoyTap: 0.03} }

	for _, tc := range []struct {
		name      string
		learner   func(float64) simLearner
		sharpen   bool
		minWithin float64 // share of runs within ±0.5 of the true level
		maxOver   float64 // share of runs overestimating by more than 0.5
		maxWords  int
	}{
		{"honest", honest, false, 0.80, 1, defaultCap},
		{"over-claimer", over, false, 0.70, 1, defaultCap},
		{"cautious", cautious, false, 0, 0.05, defaultCap},
		{"honest, sharpened", honest, true, 0.80, 1, sharpenCap},
		{"over-claimer, sharpened", over, true, 0.70, 1, sharpenCap},
		{"cautious, sharpened", cautious, true, 0, 0.05, sharpenCap},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := simulate(t, tc.learner, tc.sharpen, runs)
			within, over := float64(s.within)/float64(s.runs), float64(s.over)/float64(s.runs)
			t.Logf("within ±0.5: %.0f%%, overestimated: %.1f%%, longest check: %d words, most made-up words: %d",
				within*100, over*100, s.maxWords, s.maxDecoys)
			if within < tc.minWithin {
				t.Errorf("within ±0.5 in %.0f%% of runs, want at least %.0f%%", within*100, tc.minWithin*100)
			}
			if over > tc.maxOver {
				t.Errorf("overestimated in %.1f%% of runs, want at most %.0f%%", over*100, tc.maxOver*100)
			}
			if s.maxWords > tc.maxWords {
				t.Errorf("a check showed %d words, want at most %d", s.maxWords, tc.maxWords)
			}
		})
	}
}

// TestDecoysPerCheck pins the decoy rate: one made-up word on every other
// screen, so a full 30-word check shows 3 and a sharpened one 6.
func TestDecoysPerCheck(t *testing.T) {
	words, pseudos := simBank()
	full := 0
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 1))
		l := simLearner{p: Estimates{0.6, 0.6, 0.6, 0.6, 0.6, 0.6, 0.6}}
		for _, sharpen := range []bool{false, true} {
			_, items := runCheck(rng, l, "1_2y", seed, sharpen, words, pseudos)
			_, shown, _ := tallies(items)
			screens := lastScreen(items)
			if shown < screens/2 || shown > (screens+1)/2 {
				t.Fatalf("seed %d: %d made-up words in %d screens, want one every other screen", seed, shown, screens)
			}
			if screens == 6 && !sharpen || screens == 12 && sharpen {
				full++
				if want := screens / 2; shown != want {
					t.Fatalf("seed %d: a full check of %d screens showed %d made-up words, want %d", seed, screens, shown, want)
				}
			}
			checkDecoys(t, items)
		}
	}
	if full == 0 {
		t.Fatal("no check ran to its cap")
	}
}

func TestEstimateFillsUntestedBands(t *testing.T) {
	items := []item{}
	add := func(band int, answers ...string) {
		for _, a := range answers {
			items = append(items, item{Seq: len(items) + 1, Kind: kindWord, Band: band, EntryID: int64(len(items) + 1), Answer: a})
		}
	}
	add(3, ansTapped, ansTapped, ansTapped, ansTapped, ansTapped, ansNotTapped)
	add(4, ansTapped, ansNotTapped, ansNotTapped, ansNotTapped, ansNotTapped, ansNotTapped)
	e := estimate(items)
	// f is the 5% prior: k3 = (5/6 − 0.05)/0.95, k4 = (1/6 − 0.05)/0.95.
	if e.K[0] != 0.9 || e.K[1] != 0.9 || math.Abs(e.K[2]-0.8246) > 0.001 || math.Abs(e.K[3]-0.1228) > 0.001 || math.Abs(e.K[4]-0.1) > 0.001 {
		t.Fatalf("estimates = %v", e.K)
	}
	if e.Weights[2] != 6 || e.Weights[0] != minWeight || e.Answered != 12 {
		t.Fatalf("weights = %v, answered = %d", e.Weights, e.Answered)
	}
	if lvl := score(e.K, simSizes).Level; lvl != 3.1 {
		t.Fatalf("level = %v, want 3.1", lvl)
	}
}
