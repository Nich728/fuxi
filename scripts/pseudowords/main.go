// Command pseudowords generates candidate made-up words for the vocabulary
// check (SYSTEM_DESIGN §9.2) from the local dictionary and sentences. It is
// a one-off tool: its output is reviewed by hand, and the approved list is
// what ships (db/migrations/00010_pseudo_words.sql).
//
//	go run ./scripts/pseudowords -db postgres://fuxi:fuxi@localhost:5433/fuxi > candidates.tsv
//
// A candidate for band b is two different characters that both appear in HSK
// words of band b or below, at least one of them first in band b, such that:
// neither order is a dictionary word (学大 is out because of 大学), the pair
// never occurs side by side in any sentence (which catches compounds and
// phrases the dictionary lacks), and neither character is a grammar particle
// that would make it read as a phrase. Each character is used at most twice.
// The output is seeded, so it is the same on every run over the same data.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// particles read as grammar, not as part of a word.
const particles = "的了吗呢吧啊们着过得地么不没很也都就在是有和把被给跟又还才再从向对这那哪什个些每一二三四五六七八九十百千万几两"

func main() {
	dsn := flag.String("db", "postgres://fuxi:fuxi@localhost:5433/fuxi?sslmode=disable", "database URL")
	perBand := flag.Int("n", 60, "candidates per band")
	seed := flag.Uint64("seed", 2026, "random seed")
	flag.Parse()
	if err := run(context.Background(), *dsn, *perBand, *seed); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type char struct {
	band   int
	pinyin string
	gloss  string
}

func run(ctx context.Context, dsn string, perBand int, seed uint64) error {
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()

	// Every dictionary word, either script, is "real".
	real := map[string]bool{}
	rows, _ := conn.Query(ctx, `SELECT simplified, traditional FROM dict_entries`)
	var simp, trad string
	if _, err := pgx.ForEachRow(rows, []any{&simp, &trad}, func() error {
		real[simp], real[trad] = true, true
		return nil
	}); err != nil {
		return fmt.Errorf("words: %w", err)
	}

	// A character's band is the lowest HSK level of a word that contains it.
	chars := map[rune]*char{}
	rows, _ = conn.Query(ctx, `SELECT simplified, hsk_level FROM dict_entries WHERE hsk_level IS NOT NULL`)
	var level int16
	if _, err := pgx.ForEachRow(rows, []any{&simp, &level}, func() error {
		for _, r := range simp {
			if !unicode.Is(unicode.Han, r) || strings.ContainsRune(particles, r) {
				continue
			}
			if c, ok := chars[r]; !ok || int(level) < c.band {
				chars[r] = &char{band: int(level)}
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("characters: %w", err)
	}

	// Each character's own reading and meaning, for the reviewer.
	rows, _ = conn.Query(ctx, `
		SELECT DISTINCT ON (simplified) simplified, pinyin_marked, definitions[1]
		FROM dict_entries WHERE char_length(simplified) = 1
		ORDER BY simplified, secondary, frequency_rank NULLS LAST, id`)
	var pinyin, gloss string
	if _, err := pgx.ForEachRow(rows, []any{&simp, &pinyin, &gloss}, func() error {
		if c, ok := chars[[]rune(simp)[0]]; ok {
			c.pinyin, c.gloss = pinyin, gloss
		}
		return nil
	}); err != nil {
		return fmt.Errorf("readings: %w", err)
	}

	// Every pair of characters that sits side by side in some sentence.
	seen := map[string]bool{}
	rows, _ = conn.Query(ctx, `SELECT zh FROM sentences`)
	var zh string
	if _, err := pgx.ForEachRow(rows, []any{&zh}, func() error {
		rs := []rune(zh)
		for i := 0; i+1 < len(rs); i++ {
			seen[string(rs[i:i+2])] = true
		}
		return nil
	}); err != nil {
		return fmt.Errorf("sentences: %w", err)
	}

	byBand := map[int][]rune{}
	for r, c := range chars {
		if c.pinyin != "" {
			byBand[c.band] = append(byBand[c.band], r)
		}
	}
	rng := rand.New(rand.NewPCG(seed, seed))
	used := map[rune]int{}
	taken := map[string]bool{}
	fmt.Println("text\tband\tpinyin\tparts")
	for band := 1; band <= 7; band++ {
		var pool []rune // characters of this band or below
		for b := 1; b <= band; b++ {
			pool = append(pool, byBand[b]...)
		}
		slices.Sort(pool) // map order is random; sort, then shuffle with the seed
		fresh := slices.Clone(byBand[band])
		slices.Sort(fresh)
		n := 0
		for tries := 0; n < perBand && tries < 200000; tries++ {
			a := fresh[rng.IntN(len(fresh))]
			b := pool[rng.IntN(len(pool))]
			if rng.IntN(2) == 0 {
				a, b = b, a
			}
			w := string([]rune{a, b})
			if a == b || used[a] >= 2 || used[b] >= 2 || taken[w] ||
				real[w] || real[string([]rune{b, a})] || seen[w] {
				continue
			}
			used[a]++
			used[b]++
			taken[w] = true
			n++
			ca, cb := chars[a], chars[b]
			fmt.Printf("%s\t%d\t%s %s\t%s + %s\n", w, band, ca.pinyin, cb.pinyin, short(ca.gloss), short(cb.gloss))
		}
	}
	return nil
}

// short trims a dictionary definition to its first sense.
func short(s string) string {
	if i := strings.IndexAny(s, ";("); i > 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
