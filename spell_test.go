// =============================================================================
// File: spell_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Merged from cats-todo's and ced's internal/spell tests (same author).
// =============================================================================

package spell

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dict loads the embedded lists once for the whole package's tests — a
// 90k-word gunzip per test would dominate the suite for no coverage.
var dict = func() *Dictionary {
	d, err := Load()
	if err != nil {
		panic(err)
	}
	return d
}()

// TestLoad_EmbeddedListsAreWhole is the smoke test for the data: the SCOWL
// list is all there and extra.txt made it in, as plain (untrusted) words.
func TestLoad_EmbeddedListsAreWhole(t *testing.T) {
	if n := dict.Len(); n < 80_000 {
		t.Fatalf("dictionary has %d words; the embedded list looks truncated", n)
	}
	if !dict.Known("goroutine") || !dict.Known("worktree") {
		t.Error("extra.txt's words are missing")
	}
	if dict.Trusted("goroutine") || dict.Trusted("the") {
		t.Error("an embedded word is trusted; only caller lists, user files and Add should be")
	}
}

// TestKnown_IsLenientAboutFormNotSpelling: a capital, a lowercase proper
// noun, a possessive and a curly apostrophe are all the same correctly
// spelled word; a misspelling is still a misspelling.
func TestKnown_IsLenientAboutFormNotSpelling(t *testing.T) {
	yes := []string{
		"the", "The", "Name", "cats", "running", "happiest", "don't", "don’t",
		"editor's", "english", "monday", "python", "json", "worktree",
	}
	for _, w := range yes {
		if !dict.Known(w) {
			t.Errorf("Known(%q) = false, want true", w)
		}
	}
	no := []string{"", "teh", "nmae", "recieve", "definately", "wrods", "adress"}
	for _, w := range no {
		if dict.Known(w) {
			t.Errorf("Known(%q) = true, want false", w)
		}
	}
}

// TestHas_FoldsCaseButNotApostrophes: Has is the case-lenient core under
// Known — "Name" and "monday" pass — but a possessive is not a piece of
// anything, so "editor's" is Known's business only. And the title-case fold
// is built from the lowercase form, so an all-caps or all-lowercase proper
// noun finds its capitalized entry.
func TestHas_FoldsCaseButNotApostrophes(t *testing.T) {
	for _, w := range []string{"name", "Name", "NAME", "monday", "Monday"} {
		if !dict.Has(w) {
			t.Errorf("Has(%q) = false, want true", w)
		}
	}
	if dict.Has("editor's") {
		t.Error("Has folded a possessive; that is Known's job")
	}
	if !dict.Known("editor's") {
		t.Error("Known lost the possessive fold")
	}
	aaron := New("Aaron")
	for _, w := range []string{"AARON", "aaron", "Aaron"} {
		if !aaron.Has(w) {
			t.Errorf(`Has(%q) did not find "Aaron"`, w)
		}
	}
	if aaron.Has("Aaro") {
		t.Error("Has matched a prefix")
	}
}

// TestNew_HoldsExactlyItsWords: the test constructor knows what it was given
// and nothing from the embedded lists, and trusts none of it.
func TestNew_HoldsExactlyItsWords(t *testing.T) {
	d := New("user", " name ", "")
	if !d.Known("user") || !d.Known("Name") {
		t.Error("New lost a word it was given")
	}
	if d.Known("the") {
		t.Error("New loaded the embedded lists")
	}
	if d.Len() != 2 {
		t.Errorf("Len = %d, want 2 (blank skipped)", d.Len())
	}
	if d.Trusted("user") {
		t.Error("New's words should be plain list words, not trusted")
	}
}

// TestLoadWith_CallerListsJoinTheirTier: a caller's compiled-in list is
// known either way, and trusted only when it says so — the trusted list's
// words come back trusted in any case, the plain list's not at all.
func TestLoadWith_CallerListsJoinTheirTier(t *testing.T) {
	d, err := LoadWith([]List{
		{Name: "ident.txt", Data: []byte("# ids\nomitempty\nCfg\n"), Trusted: true},
		{Name: "plain.txt", Data: []byte("zorbulate\n")},
	})
	if err != nil {
		t.Fatalf("LoadWith: %v", err)
	}
	for _, w := range []string{"omitempty", "cfg", "Cfg", "zorbulate", "the"} {
		if !d.Known(w) {
			t.Errorf("Known(%q) = false", w)
		}
	}
	if !d.Trusted("omitempty") || !d.Trusted("CFG") {
		t.Error("a trusted list's words are not trusted")
	}
	if d.Trusted("zorbulate") {
		t.Error("a plain list's word is trusted")
	}
}

// TestLoadWith_BrokenCallerListRefuses: a caller list that cannot be read is
// a broken build, not a broken machine, so there is no dictionary to
// degrade to — and the error says which list.
func TestLoadWith_BrokenCallerListRefuses(t *testing.T) {
	long := bytes.Repeat([]byte("a"), 70_000) // past bufio.Scanner's line limit
	d, err := LoadWith([]List{{Name: "ident.txt", Data: long}})
	if err == nil || d != nil {
		t.Fatalf("LoadWith(broken list) = %v, %v; want nil and an error", d, err)
	}
	if !strings.Contains(err.Error(), "ident.txt") {
		t.Errorf("the error %q does not name the list", err)
	}
}

// TestLoad_UserFilesAreKnownAndTrusted: a user dictionary's words are known
// and trusted (somebody added them on purpose); a missing file is the
// fresh-install normal and an empty path is skipped — neither is an error.
func TestLoad_UserFilesAreKnownAndTrusted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dictionary.txt")
	if err := os.WriteFile(path, []byte("# mine\n\nwrods\n  Zorbulate  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Load(path, filepath.Join(dir, "missing.txt"), "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, w := range []string{"wrods", "Wrods", "Zorbulate", "zorbulate"} {
		if !d.Known(w) {
			t.Errorf("Known(%q) = false after loading the user file", w)
		}
	}
	if !d.Trusted("zorbulate") {
		t.Error("a user word is not trusted")
	}
}

// TestLoad_UnreadableUserFileDegrades: a user file that exists but cannot be
// read costs only its own words. The dictionary still comes back, with the
// error alongside for the caller to hold or refuse on — and the error names
// the file exactly once.
func TestLoad_UnreadableUserFileDegrades(t *testing.T) {
	dir := t.TempDir() // a directory: opens, but cannot be read as lines
	good := filepath.Join(t.TempDir(), "dictionary.txt")
	if err := os.WriteFile(good, []byte("zorbulate\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := Load(dir, good)
	if err == nil {
		t.Fatal("Load(directory) returned no error, want one")
	}
	if d == nil || !d.Known("the") {
		t.Fatal("an unreadable user file cost the embedded lists")
	}
	if !d.Known("zorbulate") {
		t.Error("an unreadable user file cost the readable one after it")
	}
	if n := strings.Count(err.Error(), dir); n != 1 {
		t.Errorf("the error names the file %d times, want once: %v", n, err)
	}
}

// TestFileErr_NamesTheFileOnce: an os error already carries its path and is
// passed through; a scanner error does not, and gets the path in front.
func TestFileErr_NamesTheFileOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dictionary.txt")
	long := append(bytes.Repeat([]byte("a"), 70_000), '\n')
	if err := os.WriteFile(path, long, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load of an over-long line returned no error")
	}
	if n := strings.Count(err.Error(), path); n != 1 {
		t.Errorf("a scanner error names the file %d times, want once: %v", n, err)
	}
}
