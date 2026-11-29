// =============================================================================
// File: spell.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Extracted from cats-todo's and ced's internal/spell packages (same author),
// which had grown two copies of this code and its word lists.
// =============================================================================

// Package spell is an English word list with the lookups a spell checker
// needs: "is this word known", "then what did they mean", and "remember this
// word for next time". It holds no TOKENIZER on purpose. Deciding which runs
// of text are words — prose in a prompt, the pieces of an identifier — is
// where each program's judgement lives, and that differs per consumer:
//
//	cats-todo   prompt prose     skips paths, flags, `code`, CamelCase
//	ced         struct-tag names splits userName / user_name, compounds
//	              │
//	              └─ both ask ─►  spell.Dictionary  (this package)
//	                               Known · Has · Trusted · Suggest · Candidates
//	                               Add · AppendWord · Load / LoadWith
//
// It is deliberately a CHECKER and not a speller. There are no affix rules
// and no language model — just "is this word in the list", asked of whatever
// the caller decided is a word.
//
// The word list is SCOWL's en_US (size 60) expanded from its hunspell affix
// rules into a flat list — about 90k forms, 250 KB gzipped, embedded in the
// binary — plus extra.txt, the everyday vocabulary of software work that a
// general-purpose English list leaves out (json, goroutine, refactor…). Both
// are embedded so a check works the same on every machine and needs nothing
// installed; a system dictionary would have made the feature Unix-only and,
// on macOS, considerably noisier (its web2 list is headwords only — no
// plurals, no "running").
//
// # Two tiers of "known"
//
//	words   ─ SCOWL + extra.txt + caller lists + user files   → Known, Has
//	trusted ─ trusted caller lists + user files + Add          → Trusted
//
// A word in either set is spelled correctly. The second set exists for a
// caller that accepts RUN-TOGETHER words ("createdat", "apikey") by splitting
// them into known pieces: SCOWL is full of three-letter words (pas, con, sep,
// rec) that would let a typo split too — "pasword" is "pas" + "word" — so
// such a caller needs to tell a word somebody CHOSE (a curated list, the
// user's own dictionary) from one that merely happens to be English. A
// caller that checks whole words only, as a prose checker does, never asks
// Trusted and can ignore the tier entirely.
package spell

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed en_US.txt.gz
var enUS []byte

//go:embed extra.txt
var extra []byte

// Dictionary is a set of known words. It is safe for concurrent reads once
// built; Add is the one mutator and must not race a reader (see Add).
type Dictionary struct {
	// words is every spelling the check accepts, as listed (case kept, so a
	// proper noun stays capitalized for Suggest to hand back).
	words map[string]struct{}
	// trusted is the subset somebody chose on purpose, keyed lowercase. See
	// the package comment.
	trusted map[string]struct{}
}

// List is one extra word list a caller compiles in beside the embedded ones —
// typically its own //go:embed'ded file. Data has the user-file shape: one
// word per line, '#' comments and blank lines ignored. Trusted puts the
// words in the trusted tier as well (see the package comment).
type List struct {
	// Name says which list a parse error came from; the bytes are the
	// caller's, so only the caller knows what to call them.
	Name    string
	Data    []byte
	Trusted bool
}

// Load builds the dictionary from the embedded lists plus each of userFiles
// that exists. It is LoadWith with no caller lists; see there.
func Load(userFiles ...string) (*Dictionary, error) {
	return LoadWith(nil, userFiles...)
}

// LoadWith builds the dictionary from the embedded lists, then each of lists,
// then each of userFiles that exists. A user file is one word per line, '#'
// comments and blank lines ignored — the same shape as extra.txt, so a user
// can grow one in an editor — and its words are trusted: somebody added them
// on purpose. An empty path is skipped, so a caller can pass "the project
// file, if there is a project" without building the slice conditionally.
//
// A missing user file is not an error: it is the normal state of a fresh
// install. A file that exists but cannot be read is skipped and REPORTED: the
// dictionary still comes back, with the errors (one per file, joined)
// alongside. That is the policy that lets a caller choose its own. ced keeps
// the dictionary and holds the error, since the embedded lists are what make
// the check useful at all and an editor feature should degrade rather than
// vanish; cats-todo refuses, since a dictionary silently missing the words
// someone added flags exactly what they told it not to.
//
// A nil dictionary comes back only when the EMBEDDED or caller lists fail to
// parse — a broken build, not a broken machine.
func LoadWith(lists []List, userFiles ...string) (*Dictionary, error) {
	d := newEmpty(100_000)

	zr, err := gzip.NewReader(bytes.NewReader(enUS))
	if err != nil {
		return nil, fmt.Errorf("en_US.txt.gz: %w", err)
	}
	if err := d.addFrom(zr, false); err != nil {
		return nil, fmt.Errorf("en_US.txt.gz: %w", err)
	}
	if err := d.addFrom(bytes.NewReader(extra), false); err != nil {
		return nil, fmt.Errorf("extra.txt: %w", err)
	}
	for _, l := range lists {
		if err := d.addFrom(bytes.NewReader(l.Data), l.Trusted); err != nil {
			return nil, fmt.Errorf("%s: %w", l.Name, err)
		}
	}

	var errs []error
	for _, path := range userFiles {
		if path == "" {
			continue
		}
		if err := d.addFile(path); err != nil {
			errs = append(errs, fileErr(path, err))
		}
	}
	return d, errors.Join(errs...)
}

// fileErr makes sure an error about a user file names the file. The os
// package's errors already do ("open /x: permission denied"); a scanner's do
// not ("token too long"), and an error nobody can trace to a file is one
// nobody can fix. Wrapping both kinds would print the path twice.
func fileErr(path string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return err
	}
	return fmt.Errorf("%s: %w", path, err)
}

// New builds a dictionary holding exactly words and none of the embedded
// lists. It is for tests that want to say precisely which words are known
// without paying for the 90k-word gunzip; the words are plain list words, not
// trusted ones (Add them for that).
func New(words ...string) *Dictionary {
	d := newEmpty(len(words))
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			d.words[w] = struct{}{}
		}
	}
	return d
}

// newEmpty allocates the two sets, sized for the expected word count. The
// trusted set is left to grow: it is a few hundred words at most.
func newEmpty(size int) *Dictionary {
	return &Dictionary{
		words:   make(map[string]struct{}, size),
		trusted: make(map[string]struct{}),
	}
}

// addFile reads one user dictionary into both sets. A missing file is
// silently fine (see LoadWith); the error comes back only for a file that is
// there and cannot be read.
func (d *Dictionary) addFile(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	return d.addFrom(f, true)
}

// addFrom reads one word per line into the set, and into the trusted set as
// well when trust is true. Comments and surrounding space are dropped; a
// "word" with spaces inside is kept whole and will simply never match, which
// is harmless.
//
// A file that fails part-way leaves the words read before the failure in
// place. That is deliberate rather than tidy: those words are spelled
// correctly whatever went wrong after them, and rolling them back would cost
// a second pass to buy nothing.
func (d *Dictionary) addFrom(r io.Reader, trust bool) error {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		d.words[line] = struct{}{}
		if trust {
			d.trusted[strings.ToLower(line)] = struct{}{}
		}
	}
	return sc.Err()
}

// Len is how many words the dictionary holds.
func (d *Dictionary) Len() int { return len(d.words) }

// Known reports whether word is in the dictionary, allowing for the ways a
// correctly spelled word differs from its listed form:
//
//   - a capital the writing put there — a sentence-initial "The", or the
//     "Name" an identifier convention made of userName (see Has);
//   - a proper noun written lowercase ("english", "monday", "python") — the
//     list has these capitalized, and flagging the case would be flagging
//     style, which is not a spell checker's business;
//   - a possessive ("editor's"), which the list does not carry — the "'s"
//     forms were dropped when it was built, since they double its size and
//     say nothing a suffix strip does not;
//   - a typographic apostrophe ("don’t" for "don't").
func (d *Dictionary) Known(word string) bool {
	if word == "" {
		return false
	}
	word = strings.ReplaceAll(word, "’", "'")
	if d.Has(word) {
		return true
	}
	if base, ok := strings.CutSuffix(word, "'s"); ok && d.Has(base) {
		return true
	}
	return false
}

// Has is the case-lenient lookup under Known, WITHOUT Known's apostrophe and
// possessive folds: as written, then lowercased, then with just the first
// letter capitalized. It is exported for callers that build words out of
// pieces (a compound splitter), where "word's" is never a piece and the fold
// would only cost time.
func (d *Dictionary) Has(w string) bool {
	if _, ok := d.words[w]; ok {
		return true
	}
	lower := strings.ToLower(w)
	if lower != w {
		if _, ok := d.words[lower]; ok {
			return true
		}
	}
	// Title-case is built from the LOWERCASE form, so any casing of a
	// capitalized entry finds it — "AARON" (a SCREAMING_SNAKE piece) and
	// "aaron" both match "Aaron" — the same leniency the lowercase fold
	// gives a lowercase entry. A mixed casing ("aARON") matches as well;
	// the tokenizers never hand one over (an internal capital marks an
	// identifier in prose, and a camelCase boundary in a name), so the
	// lookup does not spend a rule on it.
	first, size := utf8.DecodeRuneInString(lower)
	title := string(unicode.ToUpper(first)) + lower[size:]
	if title != w {
		if _, ok := d.words[title]; ok {
			return true
		}
	}
	return false
}

// Trusted reports whether w (any case) is in the trusted tier: a word from a
// trusted caller list, a user file, or Add. See the package comment for what
// the tier is for.
func (d *Dictionary) Trusted(w string) bool {
	_, ok := d.trusted[strings.ToLower(w)]
	return ok
}
