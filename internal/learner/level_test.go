package learner

import (
	"slices"
	"testing"
)

// The scoring rules of SYSTEM_DESIGN §9.4.
func TestScore(t *testing.T) {
	sizes := map[int]int{1: 300, 2: 200, 3: 500, 4: 1000, 5: 1000, 6: 1000, 7: 5600}
	tests := []struct {
		name    string
		k       Estimates
		level   float64
		vocab   int
		assumed []int
	}{
		// The design's example: solid through HSK 2, 60% of HSK 3.
		{"edge in HSK 3", Estimates{0.96, 0.88, 0.6, 0.14, 0.04}, 2.6, 288 + 176 + 300 + 140 + 40, []int{1}},
		{"beginner", Estimates{0.4, 0.1}, 0.4, 120 + 20, nil},
		{"everything", Estimates{1, 1, 1, 1, 1, 1, 1}, 7, 9600, []int{1, 2, 3, 4, 5, 6, 7}},
		// A harder band can't score above an easier one.
		{"smoothed", Estimates{0.5, 0.9, 0.8}, 0.5, 150 + 100 + 250, nil},
		{"exactly solid", Estimates{0.9, 0.7, 0.3}, 2.3, 270 + 140 + 150, []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := score(tt.k, sizes)
			if r.Level != tt.level || r.Vocab != tt.vocab || !slices.Equal(r.AssumedBands, tt.assumed) {
				t.Fatalf("score = level %v, vocab %d, assumed %v; want %v, %d, %v", r.Level, r.Vocab, r.AssumedBands, tt.level, tt.vocab, tt.assumed)
			}
		})
	}
}

// The prior fades as evidence builds up (SYSTEM_DESIGN §9.7).
func TestBlend(t *testing.T) {
	prior, weights := manualPrior(2)
	var known, seen [Bands]int
	if k := blend(prior, weights, known, seen); k != prior {
		t.Fatalf("no evidence: %v, want the prior %v", k, prior)
	}
	seen[2], known[2] = 30, 27 // 90% of 30 HSK 3 words known
	k := blend(prior, weights, known, seen)
	if got := round1(k[2]); got != 0.7 { // (27 + 10 × 0) / 40
		t.Fatalf("HSK 3 = %v, want 0.7", k[2])
	}
	if k[0] != 0.9 || k[1] != 0.9 {
		t.Fatalf("bands without evidence moved: %v", k)
	}
}

func TestManualPrior(t *testing.T) {
	k, w := manualPrior(3)
	if k != (Estimates{0.9, 0.9, 0.9}) || w[6] != manualWeight {
		t.Fatalf("manualPrior(3) = %v, %v", k, w)
	}
	if r := score(k, map[int]int{}); r.Level != 3 || !slices.Equal(r.AssumedBands, []int{1, 2, 3}) {
		t.Fatalf("score = %+v", r)
	}
}
