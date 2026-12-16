package study

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Nich728/fuxi/internal/study/studydb"
)

// ExerciseContent is what the client needs to show and check an exercise
// card (SYSTEM_DESIGN §6.7). The client checks the answer itself, so
// exercises will work offline once the queue is cached (M5).
type ExerciseContent struct {
	Kind string `json:"kind"` // tones | cloze | order

	// Readings are the accepted pinyin for a tones card: the note's own,
	// then the dictionary's other readings of the same hanzi (多音字).
	Readings []string `json:"readings,omitempty"`

	// The sentence, for cloze and order.
	SentenceID  int64  `json:"sentence_id,omitempty"`
	Sentence    string `json:"sentence,omitempty"`
	Translation string `json:"translation,omitempty"`

	// Cloze: the sentence around the gap, and the choices (one is Answer).
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Choices []string `json:"choices,omitempty"`

	// Order: the sentence's words, shuffled.
	Tokens []string `json:"tokens,omitempty"`

	// Answer is the expected answer: the word for cloze, the words joined
	// for order, the note's pinyin for tones.
	Answer string `json:"answer"`
}

// Sentence lengths an order exercise accepts, in words (PRD FR-X-4).
const (
	orderMinTokens = 4
	orderMaxTokens = 14
	clozeChoices   = 4
)

// fitsExercise says whether a sentence can carry a cloze or order exercise
// for word: it's in simplified script without Latin letters or digits, has
// the word as one of its words, and for order is 4–14 words long.
func fitsExercise(kind, word string, s Sentence) bool {
	if s.Tokens == nil || !slices.Contains(s.Tokens, word) {
		return false
	}
	if kind == Order {
		return len(s.Tokens) >= orderMinTokens && len(s.Tokens) <= orderMaxTokens
	}
	return kind == Cloze
}

// exerciseFits says which of cloze and order a word has a sentence for.
func exerciseFits(word string, sentences []Sentence) map[string]bool {
	fits := map[string]bool{}
	for _, kind := range []string{Cloze, Order} {
		fits[kind] = slices.ContainsFunc(sentences, func(s Sentence) bool { return fitsExercise(kind, word, s) })
	}
	return fits
}

// exerciseRand is seeded by the card and its review count, so reloading the
// queue shows the same sentence and the next review a different one.
func exerciseRand(cardID uuid.UUID, reps int) *rand.Rand {
	h := fnv.New64a()
	h.Write(cardID[:])
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(reps))
	h.Write(b[:])
	seed := h.Sum64()
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}

// buildExercise makes the content of one cloze or order card. ok is false
// when no sentence fits (the dictionary changed since the card was made).
func buildExercise(kind, word, meaning string, sentences []Sentence, pool []string, r *rand.Rand) (ExerciseContent, bool) {
	var fit []Sentence
	for _, s := range sentences {
		if fitsExercise(kind, word, s) {
			fit = append(fit, s)
		}
	}
	if len(fit) == 0 {
		return ExerciseContent{}, false
	}
	s := fit[r.IntN(len(fit))]
	ex := ExerciseContent{Kind: kind, SentenceID: s.ID, Sentence: s.ZH, Translation: s.EN}
	switch kind {
	case Cloze:
		i := strings.Index(s.ZH, word)
		ex.Before, ex.After, ex.Answer = s.ZH[:i], s.ZH[i+len(word):], word
		ex.Choices = append(distractors(word, meaning, pool, r), word)
		r.Shuffle(len(ex.Choices), func(i, j int) { ex.Choices[i], ex.Choices[j] = ex.Choices[j], ex.Choices[i] })
	case Order:
		ex.Answer = strings.Join(s.Tokens, "")
		ex.Tokens = slices.Clone(s.Tokens)
		// Shuffle until the order differs from the sentence (it always can:
		// 4+ words, and the answer is checked by text, so equal words are fine).
		for range 10 {
			r.Shuffle(len(ex.Tokens), func(i, j int) { ex.Tokens[i], ex.Tokens[j] = ex.Tokens[j], ex.Tokens[i] })
			if strings.Join(ex.Tokens, "") != ex.Answer {
				break
			}
		}
	}
	return ex, true
}

// distractors picks up to three wrong choices for a cloze card from the
// learner's own words (pool): the same length as the word, preferring the
// same length exactly, never the word itself or one its meaning mentions
// (the dictionary lists synonyms and variants there, §6.7).
func distractors(word, meaning string, pool []string, r *rand.Rand) []string {
	n := utf8.RuneCountInString(word)
	var same, other []string
	for _, w := range pool {
		if w == word || w == "" || strings.Contains(meaning, w) || strings.Contains(word, w) || strings.Contains(w, word) {
			continue
		}
		if utf8.RuneCountInString(w) == n {
			same = append(same, w)
		} else {
			other = append(other, w)
		}
	}
	r.Shuffle(len(same), func(i, j int) { same[i], same[j] = same[j], same[i] })
	r.Shuffle(len(other), func(i, j int) { other[i], other[j] = other[j], other[i] })
	out := append(same, other...)
	return out[:min(len(out), clozeChoices-1)]
}

// attachExercises fills in the exercise content of the tones, cloze and
// order cards in the queue. A cloze or order card with no sentence left
// (the dictionary was reimported) is shown as a recognition card instead.
func (s *Service) attachExercises(ctx context.Context, userID uuid.UUID, lists ...[]QueueCard) error {
	var entryIDs []int64
	needPool := false
	for _, l := range lists {
		for _, c := range l {
			if (c.Type == Cloze || c.Type == Order) && c.Kind == "word" && c.EntryID != nil {
				entryIDs = append(entryIDs, *c.EntryID)
				needPool = needPool || c.Type == Cloze
			}
		}
	}
	sentences, err := s.dict.Sentences(ctx, entryIDs)
	if err != nil {
		return fmt.Errorf("exercise sentences: %w", err)
	}
	var pool []string
	if needPool {
		if pool, err = s.clozePool(ctx, userID); err != nil {
			return err
		}
	}
	readings := map[string][]string{}
	for _, l := range lists {
		for i := range l {
			c := &l[i]
			switch {
			case c.Type == Tones && c.Fields.Pinyin != "":
				rs, ok := readings[c.Fields.Hanzi]
				if !ok {
					if rs, err = s.readings(ctx, c.Fields); err != nil {
						return err
					}
					readings[c.Fields.Hanzi] = rs
				}
				c.Exercise = &ExerciseContent{Kind: Tones, Readings: rs, Answer: c.Fields.Pinyin}
			case (c.Type == Cloze || c.Type == Order) && c.Kind == "word" && c.EntryID != nil:
				ex, ok := buildExercise(c.Type, c.Fields.Hanzi, c.Fields.Meaning, sentences[*c.EntryID], pool, exerciseRand(c.CardID, c.Reps))
				if ok {
					c.Exercise = &ex
				}
			}
		}
	}
	return nil
}

// readings are the pinyin a tones card accepts: the note's own first, then
// any other reading the dictionary has for the same hanzi.
func (s *Service) readings(ctx context.Context, f Fields) ([]string, error) {
	out := []string{f.Pinyin}
	entries, err := s.dict.Headword(ctx, f.Hanzi)
	if err != nil {
		return nil, fmt.Errorf("readings of %s: %w", f.Hanzi, err)
	}
	for _, e := range entries {
		if e.Pinyin != "" && !slices.Contains(out, e.Pinyin) {
			out = append(out, e.Pinyin)
		}
	}
	return out, nil
}

// clozePool is the words wrong cloze choices come from: the learner's own,
// topped up with HSK 1 and 2 words when there are few.
func (s *Service) clozePool(ctx context.Context, userID uuid.UUID) ([]string, error) {
	pool, err := s.q.ListUserWords(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list words: %w", err)
	}
	for level := 1; len(pool) < 50 && level <= 2; level++ {
		words, err := s.dict.LevelWords(ctx, level)
		if err != nil {
			return nil, fmt.Errorf("level words: %w", err)
		}
		for _, w := range words {
			pool = append(pool, w.Hanzi)
		}
	}
	return pool, nil
}

// noteFits says which of cloze and order a new word note has a sentence for.
func (s *Service) noteFits(ctx context.Context, n NewNote, deckTypes []string) (map[string]bool, error) {
	if n.Kind != "word" || n.EntryID == nil || (!slices.Contains(deckTypes, Cloze) && !slices.Contains(deckTypes, Order)) {
		return nil, nil
	}
	sentences, err := s.dict.Sentences(ctx, []int64{*n.EntryID})
	if err != nil {
		return nil, fmt.Errorf("exercise sentences: %w", err)
	}
	return exerciseFits(n.Fields.Hanzi, sentences[*n.EntryID]), nil
}

// addCardTypes gives a deck's existing word notes the cards of types the
// deck just turned on (SYSTEM_DESIGN §6.7). Card ids are derived from the
// note and type, so running it twice adds nothing.
func (s *Service) addCardTypes(ctx context.Context, userID uuid.UUID, deck Deck, added []string) error {
	if len(added) == 0 {
		return nil
	}
	notes, err := s.q.ListDeckWordNotes(ctx, studydb.ListDeckWordNotesParams{UserID: userID, DeckID: deck.ID})
	if err != nil {
		return fmt.Errorf("list notes: %w", err)
	}
	var entryIDs []int64
	for _, n := range notes {
		if n.EntryID != nil {
			entryIDs = append(entryIDs, *n.EntryID)
		}
	}
	var sentences map[int64][]Sentence
	if slices.Contains(added, Cloze) || slices.Contains(added, Order) {
		if sentences, err = s.dict.Sentences(ctx, entryIDs); err != nil {
			return fmt.Errorf("exercise sentences: %w", err)
		}
	}
	params, err := s.params.UserParams(ctx, userID)
	if err != nil {
		return err
	}
	now := s.clock.Now()
	return s.inTx(ctx, func(q *studydb.Queries, _ pgx.Tx) error {
		for _, n := range notes {
			var f Fields
			if err := json.Unmarshal(n.Fields, &f); err != nil {
				return fmt.Errorf("decode note %s: %w", n.ID, err)
			}
			var fits map[string]bool
			if n.EntryID != nil {
				fits = exerciseFits(f.Hanzi, sentences[*n.EntryID])
			}
			for _, t := range cardTypesFor("word", f, added, fits) {
				if !slices.Contains(added, t) {
					continue // cardTypesFor's fallback recognition card
				}
				if err := insertCard(ctx, q, userID, deck.ID, n.ID, t, params.Version, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
