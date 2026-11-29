// =============================================================================
// File: suggest.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Extracted from cats-todo's and ced's internal/spell packages (same author).
// The ranking is the one both editors already shared, unchanged.
// =============================================================================

// Corrections for a word the caller's checker flagged: the dictionary entries
// within a couple of typing mistakes of it, best first.
//
// This is the second half of a spell check. Known answers "is this wrong",
// which is all an underline needs; Suggest answers "then what did they mean",
// which is what a popup or picker needs, and the two are deliberately separate
// — Known runs on every redraw and must cost nothing, while Suggest runs once,
// when someone asks for it, and can afford to read the whole word list.
//
// The measure is an optimal string alignment distance — Levenshtein plus
// adjacent transposition — with the edits weighted rather than counted,
// because counting them ranks the wrong word first. Every single-edit
// neighbour of "teh" ties at one edit: "the", but also "tea", "ted", "tee" and
// "Te". What separates them is not how many mistakes each implies but which
// mistake, and two letters arriving in the wrong order is a far more likely
// accident than a letter being replaced by a different one that happens to
// spell another word. So a transposition is cheaper than a substitution, an
// apostrophe left out is cheaper still ("dont" was not a typo at all, it was a
// contraction typed at speed), and "teh" suggests "the" while "dont" suggests
// "don't".
//
// Beyond that there is no word-frequency data to rank with — SCOWL's size 60
// list is a set, not a corpus — so remaining ties break on how much of the
// front of the word survives (a typo lands in the middle or the end far more
// often than on the first letter), then on length, then alphabetically. The
// point of the last two is not that they are right but that they are stable:
// a popup whose rows move between openings is one nobody can build a habit on.

package spell

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What each kind of edit costs. The unit is a tenth of an ordinary edit, so
// that "within two mistakes" is still a round number (see suggestEdits) and
// the two discounts have somewhere to sit between the whole numbers.
const (
	costEdit       = 10 // a letter substituted, inserted or missed
	costTranspose  = 8  // two adjacent letters typed in the wrong order
	costApostrophe = 4  // an apostrophe left out, or put in where none belongs
)

// suggestEdits is how many mistakes a word may be away and still be offered,
// as a function of how long the misspelling is. Three- and four-letter words
// get one: at that length two edits reach most of the short words in English
// ("cat" is two from "dog"), and twenty unrelated three-letter words are not a
// suggestion, they are a dictionary. Longer words get two, which is what
// catches a doubled typo ("recieveing") and a word typed from memory.
func suggestEdits(n int) int {
	if n <= 4 {
		return 1
	}
	return 2
}

// Candidate is one dictionary entry within reach of a misspelling, as
// Candidates ranks it: the dictionary's own spelling, and what it cost to get
// there in tenths of an edit (a transposition is 8, an apostrophe 4, anything
// else 10).
//
// Cost is exported so a caller re-ranking for its own domain can keep it as
// the first key — the weighting is the part of the ranking that is a
// judgement, the tie-breaks after it are only there to be stable.
type Candidate struct {
	Word string
	Cost int
	// prefix is how many leading runes the entry shares with the
	// misspelling: Suggest's first tie-break, internal to its ranking.
	prefix int
}

// SuggestMax is how many corrections Suggest hands out, whatever a caller
// asks for. A cap belongs here rather than at the call site because it is a
// property of the measure: past the first handful the candidates are all at
// the far edge of the distance and have nothing to recommend them over each
// other, and a popup that scrolls is one the eye has to read rather than
// glance at. A caller re-ranking Candidates applies it to its own list too.
const SuggestMax = 8

// Suggest returns up to max corrections for word, best first, in the case the
// user typed: a misspelling that began with a capital gets capitalized
// suggestions back, so accepting one does not also change the sentence.
//
// The word is matched lowercased, because the list holds proper nouns
// capitalized and a lowercase "wednesday" should still suggest "Wednesday". A
// word the dictionary already knows suggests nothing — there is nothing to
// correct.
//
// Cost is one pass over the word list per call: about 90k length comparisons,
// of which the few thousand that survive pay for a bounded distance matrix
// over two short words. That is a few milliseconds, which is affordable
// exactly once — when the popup opens — and is why nothing should call this
// per keystroke.
func (d *Dictionary) Suggest(word string, max int) []string {
	if max <= 0 {
		return nil
	}
	max = min(max, SuggestMax)
	word = strings.ReplaceAll(word, "’", "'")
	if word == "" || d.Known(word) {
		return nil
	}
	out := d.Candidates(word)
	if len(out) > max {
		out = out[:max]
	}
	words := make([]string, 0, len(out))
	for _, s := range out {
		words = append(words, matchCase(word, s.Word))
	}
	return words
}

// Candidates is every dictionary entry within reach of word, ranked best
// first — Suggest before its cap and its case matching, and without its
// "already known" check (a caller asking for candidates has decided the word
// needs them). Exported so a caller with its own idea of a good fix can filter
// and re-rank the WHOLE reach: a cap applied first would hand an identifier
// checker eight acronyms ("usr" reaches US, USA, USB… before "user"), leaving
// it nothing to choose from.
//
// The scan is one pass over the word list; see Suggest for the cost.
func (d *Dictionary) Candidates(word string) []Candidate {
	lower := strings.ToLower(word)
	q := []rune(lower)
	edits := suggestEdits(len(q))
	limit := edits * costEdit

	// The distance rows and the candidate's runes are allocated once and
	// reused across every candidate: the matrix is at most three rows of a
	// dozen ints, and allocating that ninety thousand times is more work than
	// the arithmetic it holds.
	buf := newEditBuf(len(q) + edits + 1)
	cand := make([]rune, 0, len(q)+edits+1)
	var out []Candidate
	for w := range d.words {
		// The cheap filter first, on bytes rather than runes. Reaching a word
		// `edits` mistakes away needs at least one insertion or deletion per
		// character of length difference, whatever those edits are weighted
		// at — so a candidate further than `edits` from the query in length
		// cannot qualify. Byte length only ever over-counts (a multi-byte
		// candidate passes a filter it might not have needed to), so nothing
		// real is lost by measuring it the cheap way.
		if diff := len(w) - len(lower); diff > edits || diff < -edits {
			continue
		}
		cand = cand[:0]
		for _, r := range w {
			cand = append(cand, unicode.ToLower(r))
		}
		cost := buf.cost(q, cand, limit)
		if cost > limit {
			continue
		}
		out = append(out, Candidate{Word: w, Cost: cost, prefix: commonPrefix(q, cand)})
	}
	rankCandidates(out)
	return out
}

// rankCandidates orders candidates best first: cheapest first, then the
// longest surviving prefix, then the closest in length, then alphabetically.
// See the file comment for why the last three are tie-breaks rather than
// judgements. The alphabetical key makes the order total, which matters
// because Candidates gathers by ranging over a map.
func rankCandidates(s []Candidate) {
	sort.Slice(s, func(i, j int) bool {
		a, b := s[i], s[j]
		switch {
		case a.Cost != b.Cost:
			return a.Cost < b.Cost
		case a.prefix != b.prefix:
			return a.prefix > b.prefix
		case len(a.Word) != len(b.Word):
			return len(a.Word) < len(b.Word)
		}
		return a.Word < b.Word
	})
}

// matchCase returns fixed in the case typed: capitalized when the misspelling
// was, and otherwise exactly as the dictionary holds it — which is what lets a
// suggestion for "wendesday" arrive as "Wednesday" rather than being flattened
// to lowercase on the way in.
func matchCase(typed, fixed string) string {
	first, _ := utf8.DecodeRuneInString(typed)
	if !unicode.IsUpper(first) {
		return fixed
	}
	r, size := utf8.DecodeRuneInString(fixed)
	if r == utf8.RuneError || unicode.IsUpper(r) {
		return fixed
	}
	return string(unicode.ToUpper(r)) + fixed[size:]
}

// commonPrefix is how many leading runes a and b share.
func commonPrefix(a, b []rune) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

// indelCost is what it costs to insert or drop one rune — the apostrophe
// discount, and the whole of why "dont" suggests "don't" ahead of the eight
// three- and four-letter words one ordinary edit away from it.
func indelCost(r rune) int {
	if r == '\'' {
		return costApostrophe
	}
	return costEdit
}

// editBuf is the three rows a weighted optimal-string-alignment matrix needs,
// kept so a scan of the whole word list allocates none. Two rows would do for
// plain Levenshtein; the third is what the transposition rule reads back into.
type editBuf struct{ prev2, prev, cur []int }

// newEditBuf allocates the three rows, each n cells wide.
func newEditBuf(n int) *editBuf {
	return &editBuf{prev2: make([]int, n), prev: make([]int, n), cur: make([]int, n)}
}

// cost is the weighted edit distance from a to b, computed no further than
// limit, which is what makes a scan of ninety thousand words cheap — the
// great majority of them are given up on within their first few rows.
//
// When to give up is the subtle part. A cell is reached from the row above
// (insert, drop, substitute: each adds ≥ 0) or, by the transposition rule,
// from TWO rows above at +costTranspose. So once row i is written, nothing
// below it can come in under
//
//	floor = min(min(row i), min(row i-1) + costTranspose)
//
// — every later row is bounded by the same two terms, by induction — and the
// walk stops with limit+1 only when floor is over the limit. Looking at row i
// alone (as this code once did, in both editors' copies) is wrong: row i can
// be all over the limit while row i-1 still holds a cell a transposition
// brings back under it — "abacd" → "'aabdc" costs exactly 20, yet row 4 is all
// 22+ (row 3's 12 plus the "cd"/"dc" swap is the 20), so a limit-20 scan
// dropped a candidate it should have offered.
// TestEditCost_EarlyExitSeesTwoRowsBack pins it; FuzzEditCost checks the
// property in general.
//
// So any answer above limit means only "further than that", not a distance: a
// walk that aborts says limit+1 and a walk that runs to the end of a short
// word says whatever it really cost. Callers compare against limit and ask no
// more of the number than that.
//
// The alignment is OSA rather than full Damerau-Levenshtein: OSA forbids
// editing a substring it has already transposed, which makes it not quite a
// metric, and true Damerau costs an alphabet-sized table per call. The
// difference only shows on words three or more edits apart — further than
// anything is offered from here at all.
//
// The matrix, for a = "teh", b = "the" (costs in tenths):
//
//	    ""  t   h   e
//	""   0  10  20  30
//	t   10   0  10  20
//	e   20  10  10  10
//	h   30  20  10   8  ← row "t" column "t" (0) + costTranspose:
//	                      "eh" arrived as "he", beating the 20 that
//	                      two substitutions would cost
func (e *editBuf) cost(a, b []rune, limit int) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return runsCost(b)
	}
	if lb == 0 {
		return runsCost(a)
	}
	// The matrix is walked a row per rune of a, and each row is as wide as b
	// — so the buffer, sized for the query, is indexed by the candidate and
	// has to be grown for one longer than the length filter expected.
	if len(e.cur) < lb+1 {
		*e = *newEditBuf(lb + 1)
	}
	prev2, prev, cur := e.prev2, e.prev, e.cur
	prev[0] = 0
	for j := 1; j <= lb; j++ {
		prev[j] = prev[j-1] + indelCost(b[j-1]) // the empty query: insert all of b
	}
	// prevMin is the minimum of the row above the one being written — row 0
	// to start, whose minimum is its 0 in the corner.
	prevMin := 0
	for i := 1; i <= la; i++ {
		cur[0] = prev[0] + indelCost(a[i-1]) // the empty candidate: drop all of a
		rowMin := cur[0]
		for j := 1; j <= lb; j++ {
			sub := costEdit
			if a[i-1] == b[j-1] {
				sub = 0
			}
			c := min(prev[j]+indelCost(a[i-1]), cur[j-1]+indelCost(b[j-1]))
			c = min(c, prev[j-1]+sub)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				c = min(c, prev2[j-2]+costTranspose) // the two letters arrived swapped
			}
			cur[j] = c
			rowMin = min(rowMin, c)
		}
		// The floor from the comment above: this row, or the row above it
		// plus a transposition, whichever is lower.
		if min(rowMin, prevMin+costTranspose) > limit {
			return limit + 1
		}
		prevMin = rowMin
		prev2, prev, cur = prev, cur, prev2
	}
	// The last row written is prev, the rotation above having moved it there.
	e.prev2, e.prev, e.cur = prev2, prev, cur
	return prev[lb]
}

// runsCost is what dropping (or inserting) every rune of s costs — the answer
// when one of the two words is empty.
func runsCost(s []rune) int {
	total := 0
	for _, r := range s {
		total += indelCost(r)
	}
	return total
}
