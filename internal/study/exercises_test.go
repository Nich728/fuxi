package study

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestExerciseFits(t *testing.T) {
	s := func(tokens ...string) Sentence { return Sentence{ZH: strings.Join(tokens, ""), Tokens: tokens} }
	tests := []struct {
		name       string
		sentences  []Sentence
		cloze, ord bool
	}{
		{"fits both", []Sentence{s("我", "有", "一", "本", "词典")}, true, true},
		{"too short to order", []Sentence{s("这", "是", "词典")}, true, false},
		{"too long to order", []Sentence{s(append(slices.Repeat([]string{"很"}, 14), "词典")...)}, true, false},
		{"only inside a longer word", []Sentence{s("我", "有", "一", "本", "词典学")}, false, false},
		{"traditional or Latin", []Sentence{{ZH: "我有一本詞典", Tokens: nil}}, false, false},
		{"none", nil, false, false},
	}
	for _, tt := range tests {
		got := exerciseFits("词典", tt.sentences)
		if got[Cloze] != tt.cloze || got[Order] != tt.ord {
			t.Errorf("%s: fits = %v, want cloze %v order %v", tt.name, got, tt.cloze, tt.ord)
		}
	}
}

func TestBuildExercise(t *testing.T) {
	sentences := []Sentence{
		{ID: 7, ZH: "我有一本词典。", EN: "I have a dictionary.", Tokens: []string{"我", "有", "一", "本", "词典"}},
		{ID: 8, ZH: "这本词典很好。", EN: "This dictionary is good.", Tokens: []string{"这", "本", "词典", "很", "好"}},
	}
	pool := []string{"词典", "字典", "老师", "学生", "猫", "朋友", "电脑"}
	card := uuid.MustParse("01900000-0000-7000-8000-000000000001")

	cloze, ok := buildExercise(Cloze, "词典", "dictionary; also written 字典", sentences, pool, exerciseRand(card, 0))
	if !ok {
		t.Fatal("no cloze")
	}
	if cloze.Before+cloze.Answer+cloze.After != cloze.Sentence || cloze.Answer != "词典" || cloze.Translation == "" {
		t.Fatalf("cloze = %+v", cloze)
	}
	if len(cloze.Choices) != 4 || !slices.Contains(cloze.Choices, "词典") || slices.Contains(cloze.Choices, "字典") {
		t.Fatalf("choices = %v: want 4, with the word, without a listed synonym", cloze.Choices)
	}
	for _, c := range cloze.Choices {
		if c != "词典" && len([]rune(c)) != 2 {
			t.Errorf("choice %q isn't the word's length", c)
		}
	}

	// The same card and review count give the same exercise.
	again, _ := buildExercise(Cloze, "词典", "dictionary; also written 字典", sentences, pool, exerciseRand(card, 0))
	if again.SentenceID != cloze.SentenceID || !slices.Equal(again.Choices, cloze.Choices) {
		t.Fatalf("not deterministic: %+v vs %+v", again, cloze)
	}
	// Over a few reviews, both sentences come up.
	seen := map[int64]bool{}
	for reps := range 20 {
		ex, _ := buildExercise(Order, "词典", "", sentences, pool, exerciseRand(card, reps))
		seen[ex.SentenceID] = true
		if strings.Join(ex.Tokens, "") == ex.Answer {
			t.Errorf("reps %d: tokens %v not shuffled", reps, ex.Tokens)
		}
		got := slices.Clone(ex.Tokens)
		slices.Sort(got)
		var want []string
		for _, s := range sentences {
			if s.ID == ex.SentenceID {
				want = slices.Clone(s.Tokens)
			}
		}
		slices.Sort(want)
		if !slices.Equal(got, want) || ex.Answer != strings.Join(func() []string {
			for _, s := range sentences {
				if s.ID == ex.SentenceID {
					return s.Tokens
				}
			}
			return nil
		}(), "") {
			t.Errorf("order = %+v", ex)
		}
	}
	if len(seen) != 2 {
		t.Errorf("sentences seen over 20 reviews = %v, want both", seen)
	}

	if _, ok := buildExercise(Order, "猫", "cat", sentences, pool, exerciseRand(card, 0)); ok {
		t.Error("built an exercise with no sentence for the word")
	}
}
