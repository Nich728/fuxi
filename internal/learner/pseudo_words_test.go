package learner_test

import (
	"context"
	"testing"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/Nich728/fuxi/internal/platform/testdb"
)

// TestPseudoWords checks the shipped list of made-up words (SYSTEM_DESIGN
// §9.2): two different Chinese characters each, and enough per band that a
// retaken check can avoid words the learner has already seen.
func TestPseudoWords(t *testing.T) {
	const minPerBand = 40
	ctx := context.Background()
	pool := testdb.Start(t, true)

	rows, err := pool.Query(ctx, `SELECT text, band FROM pseudo_words`)
	if err != nil {
		t.Fatal(err)
	}
	perBand := map[int]int{}
	words := map[string]bool{}
	var text string
	var band int
	if _, err := pgx.ForEachRow(rows, []any{&text, &band}, func() error {
		rs := []rune(text)
		if len(rs) != 2 || rs[0] == rs[1] || !unicode.Is(unicode.Han, rs[0]) || !unicode.Is(unicode.Han, rs[1]) {
			t.Errorf("%q is not two different Chinese characters", text)
			return nil
		}
		if words[string([]rune{rs[1], rs[0]})] {
			t.Errorf("%q is in the list in both orders", text)
		}
		words[text] = true
		perBand[band]++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for b := 1; b <= 7; b++ {
		if perBand[b] < minPerBand {
			t.Errorf("band %d has %d made-up words, want at least %d", b, perBand[b], minPerBand)
		}
	}
}
