// =============================================================================
// File: suggest_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Merged from cats-todo's and ced's internal/spell tests (same author).
// =============================================================================

package spell

import (
	"slices"
	"testing"
	"time"
	"unicode/utf8"
)

// TestSuggestOffersTheWordThatWasMeant is the whole feature in one table: for
// a misspelling anyone actually types, the word they meant is the first row of
// the popup. Every case here is a real class of mistake — a transposition, a
// doubled letter, a missing one, a substituted vowel, a contraction typed
// without its apostrophe — and the ordering rules exist to make exactly this
// pass (see the file comment in suggest.go).
func TestSuggestOffersTheWordThatWasMeant(t *testing.T) {
	for _, tc := range []struct{ typo, want string }{
		{"teh", "the"},           // the transposition, and the reason edits are weighted
		{"dont", "don't"},        // a contraction, not a typo at all
		{"wrods", "words"},       // a transposition inside a longer word
		{"goign", "going"},       // and one at the end
		{"recieve", "receive"},   // i before e
		{"beleive", "believe"},   // the same, the other way round
		{"seperate", "separate"}, // the vowel everyone gets wrong
		{"occured", "occurred"},  // a consonant that should have doubled
		{"accomodate", "accommodate"},
		{"definately", "definitely"},
		{"langauge", "language"},
		{"existance", "existence"},
		{"sugestion", "suggestion"},
		{"adress", "address"},
		{"Wendesday", "Wednesday"}, // a proper noun, capitalized on the way back
		{"refactorr", "refactor"},  // a word extra.txt supplies, not SCOWL
	} {
		got := dict.Suggest(tc.typo, 8)
		if len(got) == 0 {
			t.Errorf("Suggest(%q) offered nothing, want %q first", tc.typo, tc.want)
			continue
		}
		if got[0] != tc.want {
			t.Errorf("Suggest(%q) = %v, want %q first", tc.typo, got, tc.want)
		}
	}
}

// TestSuggestKeepsTheCaseTyped: a misspelling that started a sentence gets its
// corrections capitalized, so accepting one does not also lowercase the line.
// A word the list holds capitalized keeps its capital either way — that is the
// dictionary's spelling, not the typist's.
func TestSuggestKeepsTheCaseTyped(t *testing.T) {
	if got := dict.Suggest("Teh", 3); len(got) == 0 || got[0] != "The" {
		t.Errorf("Suggest(%q) = %v, want %q first", "Teh", got, "The")
	}
	if got := dict.Suggest("teh", 3); len(got) == 0 || got[0] != "the" {
		t.Errorf("Suggest(%q) = %v, want %q first", "teh", got, "the")
	}
	// Typed lowercase, held capitalized: the correction comes back as the
	// dictionary spells it, since that is the thing being suggested.
	if got := dict.Suggest("wendesday", 3); len(got) == 0 || got[0] != "Wednesday" {
		t.Errorf("Suggest(%q) = %v, want %q first", "wendesday", got, "Wednesday")
	}
}

// TestSuggestQuiets: nothing to correct, nothing offered. A known word has no
// suggestions by definition, and a word far enough from every entry has none
// worth printing — a popup that filled itself with unrelated words for a
// deliberate nonsense string would teach the user to stop reading it.
func TestSuggestQuiets(t *testing.T) {
	for _, word := range []string{"the", "receive", "goroutine", "Wednesday", "don't"} {
		if got := dict.Suggest(word, 8); len(got) != 0 {
			t.Errorf("Suggest(%q) = %v for a word the dictionary knows, want none", word, got)
		}
	}
	if got := dict.Suggest("qwertyuiopasdf", 8); len(got) != 0 {
		t.Errorf("Suggest of a keyboard mash = %v, want none", got)
	}
	if got := dict.Suggest("", 8); got != nil {
		t.Errorf("Suggest(\"\") = %v, want nil", got)
	}
	if got := dict.Suggest("teh", 0); got != nil {
		t.Errorf("Suggest with max 0 = %v, want nil", got)
	}
}

// TestSuggestCaps: the caller's max is honoured, and the package's own cap
// applies over it however large a number is asked for.
func TestSuggestCaps(t *testing.T) {
	if got := dict.Suggest("wrods", 3); len(got) != 3 {
		t.Errorf("Suggest with max 3 returned %d rows: %v", len(got), got)
	}
	if got := dict.Suggest("wrods", 500); len(got) > SuggestMax {
		t.Errorf("Suggest with max 500 returned %d rows, want at most %d", len(got), SuggestMax)
	}
}

// TestSuggestIsStable: the same misspelling offers the same list in the same
// order every time. It is worth a test because the candidates are gathered by
// ranging over a map, whose order Go deliberately randomizes — a ranking that
// left any pair of rows tied would shuffle between openings of the popup.
func TestSuggestIsStable(t *testing.T) {
	first := dict.Suggest("wrods", 8)
	for range 20 {
		if got := dict.Suggest("wrods", 8); !slices.Equal(got, first) {
			t.Fatalf("Suggest is not stable: %v then %v", first, got)
		}
	}
}

// TestSuggestWeighting pins the three edit costs against each other, since the
// ordering they produce is the whole difference between a useful popup and a
// list of near-misses: an apostrophe left out beats a transposition, which
// beats a substitution.
func TestSuggestWeighting(t *testing.T) {
	buf := newEditBuf(8)
	apostrophe := buf.cost([]rune("dont"), []rune("don't"), 100)
	transpose := buf.cost([]rune("teh"), []rune("the"), 100)
	substitute := buf.cost([]rune("teh"), []rune("tea"), 100)
	if !(apostrophe < transpose && transpose < substitute) {
		t.Errorf("costs are apostrophe=%d transpose=%d substitute=%d, want them in that order",
			apostrophe, transpose, substitute)
	}
	// A word past the limit answers "further than that" rather than a distance
	// — exactly limit+1 when the walk gave up early, and the true cost when the
	// word was short enough to finish first. Either way it is over the limit,
	// which is the only thing the scan asks.
	if got := buf.cost([]rune("teh"), []rune("elephant"), 20); got <= 20 {
		t.Errorf("cost from %q to %q = %d, want over the limit", "teh", "elephant", got)
	}
	if got := buf.cost([]rune("transposition"), []rune("elephantine"), 20); got != 21 {
		t.Errorf("cost of a walk that should have given up = %d, want limit+1", got)
	}
	// An empty side costs one indel per rune, at that rune's own price.
	if got, want := buf.cost(nil, []rune("ab"), 100), 2*costEdit; got != want {
		t.Errorf("cost from nothing to %q = %d, want %d", "ab", got, want)
	}
}

// TestEditCost_EarlyExitSeesTwoRowsBack is the regression test for the early
// exit: "abacd" → "'aabdc" costs exactly the limit (20), reached by a
// transposition from row 3 after row 4 is already all over it. The old exit
// looked at row 4 alone, answered 21, and Suggest dropped the candidate; the
// floor now includes the row above plus a transposition (see cost).
func TestEditCost_EarlyExitSeesTwoRowsBack(t *testing.T) {
	a, b := []rune("abacd"), []rune("'aabdc")
	buf := newEditBuf(4)
	if full := buf.cost(a, b, 1<<30); full != 20 {
		t.Fatalf("unbounded cost = %d, want 20 (the fixture assumes it)", full)
	}
	if got := buf.cost(a, b, 20); got != 20 {
		t.Errorf("cost at limit 20 = %d, want 20 — the walk gave up on a reachable cell", got)
	}
	// And end to end: the candidate is offered.
	if got := New("'aabdc").Suggest("abacd", SuggestMax); !slices.Equal(got, []string{"'aabdc"}) {
		t.Errorf("Suggest(abacd) = %v, want ['aabdc]", got)
	}
}

// TestSuggestTypographicApostrophe: text written in an editor that curls
// quotes for you still gets corrections, because the two spellings of the
// character are folded before the lookup — the same fold Known does.
func TestSuggestTypographicApostrophe(t *testing.T) {
	if got := dict.Suggest("do’nt", 5); len(got) == 0 || got[0] != "don't" {
		t.Errorf("Suggest(%q) = %v, want %q first", "do’nt", got, "don't")
	}
}

// TestCandidates_IsTheWholeReachUncapped: Candidates hands a re-ranking
// caller everything within reach, past SuggestMax and in Suggest's order —
// "usr" reaches more acronyms than the cap before it reaches "user", which
// is exactly why an identifier checker needs the uncapped list.
func TestCandidates_IsTheWholeReachUncapped(t *testing.T) {
	cands := dict.Candidates("usr")
	if len(cands) <= SuggestMax {
		t.Fatalf("Candidates(usr) = %d entries, want more than the %d-row cap", len(cands), SuggestMax)
	}
	var words []string
	for i, c := range cands {
		words = append(words, c.Word)
		if i > 0 && c.Cost < cands[i-1].Cost {
			t.Fatalf("Candidates is not cheapest first at %d: %+v after %+v", i, c, cands[i-1])
		}
	}
	if !slices.Contains(words, "user") {
		t.Error(`Candidates(usr) does not reach "user"`)
	}
	// Suggest is a prefix of the same ranking, case-matched.
	if got := dict.Suggest("usr", 8); len(got) == 0 || got[0] != cands[0].Word {
		t.Errorf("Suggest(usr) = %v, want it to start with Candidates' %q", got, cands[0].Word)
	}
}

// TestSuggest_BudgetStaysAffordable is the loose budget beside
// BenchmarkSuggest: one Suggest over the full list must stay well inside the
// time a popup can spend opening. The bound is generous (a slow CI machine
// under -race is many times slower than a laptop); it exists to catch the
// early exit breaking outright, which turns milliseconds into a second.
func TestSuggest_BudgetStaysAffordable(t *testing.T) {
	start := time.Now()
	for _, w := range []string{"recieve", "wrods", "definately", "accomodate"} {
		dict.Suggest(w, SuggestMax)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("four Suggest calls took %v, want well under 2s", took)
	}
}

// BenchmarkSuggest measures one correction over the whole embedded list, on
// a mid-length typo — the cost a popup pays when it opens.
func BenchmarkSuggest(b *testing.B) {
	for b.Loop() {
		dict.Suggest("definately", SuggestMax)
	}
}

// BenchmarkKnown measures the per-word lookup a checker pays on every redraw,
// over a mix of hits, case folds and misses.
func BenchmarkKnown(b *testing.B) {
	words := []string{"the", "Running", "monday", "editor's", "wrods", "goroutine"}
	for b.Loop() {
		for _, w := range words {
			dict.Known(w)
		}
	}
}

// FuzzEditCost checks the bounded walk against an unbounded one: under the
// limit the two must agree exactly, and over it the bounded walk must say
// "further" (anything above limit). It is the property the early exit's
// soundness argument promises, so a counterexample is a candidate Suggest
// silently drops. Also: identity costs nothing, and the measure is
// symmetric (every edit's price is the same in both directions).
func FuzzEditCost(f *testing.F) {
	for _, s := range [][2]string{
		{"teh", "the"}, {"dont", "don't"}, {"recieve", "receive"},
		{"transposition", "elephantine"}, {"", "ab"}, {"abacd", "'aabdc"},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if !utf8.ValidString(a) || !utf8.ValidString(b) {
			return
		}
		ra, rb := []rune(a), []rune(b)
		if len(ra) > 24 || len(rb) > 24 {
			return // a word list holds words; long inputs only slow the search
		}
		buf := newEditBuf(4)
		full := buf.cost(ra, rb, 1<<30)
		if back := buf.cost(rb, ra, 1<<30); back != full {
			t.Fatalf("cost(%q,%q)=%d but cost(%q,%q)=%d", a, b, full, b, a, back)
		}
		if self := buf.cost(ra, ra, 0); self != 0 {
			t.Fatalf("cost(%q,%q) = %d, want 0", a, a, self)
		}
		for _, limit := range []int{costEdit, 2 * costEdit} {
			got := buf.cost(ra, rb, limit)
			switch {
			case full <= limit && got != full:
				t.Fatalf("cost(%q,%q,limit %d) = %d, want the true %d", a, b, limit, got, full)
			case full > limit && got <= limit:
				t.Fatalf("cost(%q,%q,limit %d) = %d, under the limit though the true cost is %d", a, b, limit, got, full)
			}
		}
	})
}

// FuzzSuggest feeds Suggest arbitrary text against a small dictionary: it
// must not panic, must honour the cap, and every row it offers must itself
// be a word the dictionary knows — a correction that would still be flagged
// is no correction.
func FuzzSuggest(f *testing.F) {
	d := New("the", "words", "don't", "Wednesday", "receive", "user", "use")
	for _, s := range []string{"teh", "wrods", "dont", "wendesday", "usr", "", "’", "ÄÖÜ"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, word string) {
		got := d.Suggest(word, SuggestMax)
		if len(got) > SuggestMax {
			t.Fatalf("Suggest(%q) returned %d rows, cap is %d", word, len(got), SuggestMax)
		}
		for _, w := range got {
			if !d.Known(w) {
				t.Fatalf("Suggest(%q) offered %q, which the dictionary does not know", word, w)
			}
		}
	})
}
