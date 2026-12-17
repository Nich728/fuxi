package learner

import (
	"math"
	"strconv"
)

// Bands is the number of HSK 3.0 bands: levels 1–6, and 7 for the 7–9 band
// (SYSTEM_DESIGN §9.2).
const Bands = 7

// Thresholds from SYSTEM_DESIGN §9.4 and §9.5.
const (
	solidShare   = 0.7 // a band counts toward the level from here
	assumedShare = 0.9 // a band's words are treated as known from here
)

// Estimates holds the share of words known per band; index 0 is HSK 1.
type Estimates [Bands]float64

// Result is what the estimates say about the learner (SYSTEM_DESIGN §9.4).
type Result struct {
	Estimates    Estimates
	Level        float64 // e.g. 2.6: solid through HSK 2, 60% of HSK 3
	Vocab        int     // estimated words known
	AssumedBands []int   // bands treated as known without per-word rows (§9.6)
}

// score smooths the estimates and derives the level, vocabulary estimate
// and assumed-known bands. sizes is the number of words in each band.
func score(k Estimates, sizes map[int]int) Result {
	k = smooth(k)
	r := Result{Estimates: k}
	vocab := 0.0
	solid := 0
	for b := 1; b <= Bands; b++ {
		share := k[b-1]
		vocab += share * float64(sizes[b])
		if share >= solidShare && solid == b-1 {
			solid = b
		}
		if share >= assumedShare {
			r.AssumedBands = append(r.AssumedBands, b)
		}
	}
	r.Vocab = int(math.Round(vocab))
	if solid == Bands {
		r.Level = Bands
	} else {
		r.Level = round1(float64(solid) + k[solid])
	}
	return r
}

// smooth clamps every share to 0–1 and makes the estimates monotonic: a
// harder band never scores above an easier one (SYSTEM_DESIGN §9.4).
func smooth(k Estimates) Estimates {
	for b := range k {
		k[b] = math.Max(0, math.Min(1, k[b]))
		if b > 0 && k[b] > k[b-1] {
			k[b] = k[b-1]
		}
	}
	return k
}

// blend mixes the prior (the check or a hand-set level) with direct evidence:
// k = (n × observed + w × prior) / (n + w), per band (SYSTEM_DESIGN §9.7).
// known and seen count the band's words with evidence, and how many of them
// are known.
func blend(prior, weights Estimates, known, seen [Bands]int) Estimates {
	var k Estimates
	for b := range k {
		n, w := float64(seen[b]), weights[b]
		if n+w == 0 {
			k[b] = prior[b]
			continue
		}
		k[b] = (float64(known[b]) + w*prior[b]) / (n + w)
	}
	return k
}

// manualPrior is the prior for a level set by hand: most words of every band
// up to it, none above (PRD V6). Its weight is that of a mid-length check.
func manualPrior(band int) (Estimates, Estimates) {
	var k, w Estimates
	for b := range k {
		if b < band {
			k[b] = assumedShare
		}
		w[b] = manualWeight
	}
	return k, w
}

// manualWeight is how many observations a hand-set level is worth per band,
// inside the check's 5–20 range (SYSTEM_DESIGN §9.7).
const manualWeight = 10

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// bandKey is the JSON key of a band in band_estimates ("1" … "7").
func bandKey(b int) string { return strconv.Itoa(b) }
