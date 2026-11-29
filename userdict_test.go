// =============================================================================
// File: userdict_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-29
// Copyright: 2026 Rohan Allison. All rights reserved.
// Merged from cats-todo's and ced's internal/spell tests (same author).
// =============================================================================

package spell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testHeader stands in for a program's own header (each consumer passes one).
const testHeader = "# test dictionary — one word per line.\n"

// TestAdd_TeachesALoadedDictionary: a word added to the running dictionary is
// known at once, without the 90k-word reload that learning it from a file
// would otherwise cost, and trusted like a user-file word.
func TestAdd_TeachesALoadedDictionary(t *testing.T) {
	d, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if d.Known("zorbulate") {
		t.Fatal("the test word is somehow already in the list")
	}
	d.Add("zorbulate")
	if !d.Known("zorbulate") {
		t.Error("Add did not teach the dictionary the word")
	}
	if !d.Trusted("Zorbulate") {
		t.Error("an added word is not trusted")
	}
	// Lookup stays as lenient for an added word as for a listed one.
	if !d.Known("Zorbulate") {
		t.Error("an added word is not known capitalized")
	}
	// Blank input is not a word and must not become one — an empty entry
	// would match nothing and sit in the file forever.
	before := d.Len()
	d.Add("   ")
	if d.Len() != before {
		t.Error("Add stored a blank word")
	}
}

// TestAppendWord_CreatesTheFileWithTheCallersHeader: the first word written
// to a dictionary that does not exist yet creates it, and its directory,
// under the header the caller gave — it is meant to be opened by hand.
func TestAppendWord_CreatesTheFileWithTheCallersHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "dictionary.txt")
	if err := AppendWord(path, testHeader, "zorbulate"); err != nil {
		t.Fatalf("AppendWord: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(data), testHeader+"zorbulate\n"; got != want {
		t.Errorf("created file =\n%q\nwant\n%q", got, want)
	}
	// And Load reads it back, which is the only reason the file is written.
	d, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Known("zorbulate") {
		t.Error("the word written to the file is not known after a reload")
	}
}

// TestAppendWord_HeaderShapes: a header without its final newline gets one
// (else the first word would join the comment and vanish), and an empty
// header writes nothing above the word.
func TestAppendWord_HeaderShapes(t *testing.T) {
	dir := t.TempDir()
	unfinished := filepath.Join(dir, "a.txt")
	if err := AppendWord(unfinished, "# mine", "zorbulate"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(unfinished); string(data) != "# mine\nzorbulate\n" {
		t.Errorf("header without newline wrote %q", data)
	}
	bare := filepath.Join(dir, "b.txt")
	if err := AppendWord(bare, "", "zorbulate"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(bare); string(data) != "zorbulate\n" {
		t.Errorf("empty header wrote %q", data)
	}
}

// TestAppendWord_DoesNotRepeatItself: a word the file already lists is left
// alone, whatever case it was listed in, and a hand-edited file that ends
// mid-line gets its newline before the new word rather than losing both.
func TestAppendWord_DoesNotRepeatItself(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dictionary.txt")
	if err := os.WriteFile(path, []byte("# mine\nKubernetes\ncatctl"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"kubernetes", "Kubernetes", "KUBERNETES"} {
		if err := AppendWord(path, testHeader, w); err != nil {
			t.Fatalf("AppendWord(%q): %v", w, err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(strings.ToLower(string(data)), "kubernetes"); got != 1 {
		t.Errorf("the word was written %d times:\n%s", got, data)
	}
	// The last line had no newline; the next word must not be joined onto it.
	if err := AppendWord(path, testHeader, "bytdb"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "catctlbytdb") {
		t.Errorf("the new word was joined onto an unfinished line:\n%s", data)
	}
	if !strings.HasSuffix(string(data), "bytdb\n") {
		t.Errorf("the new word is not the last line:\n%s", data)
	}
	// A file that already existed is not given the caller's header.
	if strings.Contains(string(data), testHeader) {
		t.Errorf("an existing file was given a header:\n%s", data)
	}
}

// TestAppendWord_RefusesWhatCannotBeRead: a line with a space in it is read
// back whole and can then never match a word, so it would be an entry that
// silently does nothing. Better to say so than to write it.
func TestAppendWord_RefusesWhatCannotBeRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dictionary.txt")
	for _, w := range []string{"", "   ", "two words", "with\ttab"} {
		if err := AppendWord(path, testHeader, w); err == nil {
			t.Errorf("AppendWord(%q) succeeded, want an error", w)
		}
	}
	if err := AppendWord("", testHeader, "word"); err == nil {
		t.Error("AppendWord with no path succeeded, want an error")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a refused word still created the file")
	}
	// An unreadable file is an error rather than a silent overwrite: the
	// words already in it are the user's, and appending blind would be a way
	// to lose them.
	dir := filepath.Join(t.TempDir(), "dictionary.txt")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := AppendWord(dir, testHeader, "word"); err == nil {
		t.Error("AppendWord into a directory succeeded, want an error")
	}
}

// TestReadDictFile_NilMeansNoFile: the nil-versus-empty distinction is what
// decides whether a header is written, so an existing file with no words
// must come back as an empty, non-nil set.
func TestReadDictFile_NilMeansNoFile(t *testing.T) {
	dir := t.TempDir()
	listed, _, err := readDictFile(filepath.Join(dir, "missing.txt"))
	if err != nil || listed != nil {
		t.Errorf("missing file = %v, %v; want nil, nil", listed, err)
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, []byte("# only a comment"), 0o644); err != nil {
		t.Fatal(err)
	}
	listed, needsNewline, err := readDictFile(empty)
	if err != nil || listed == nil || len(listed) != 0 || !needsNewline {
		t.Errorf("comment-only file = %v, %v, %v; want empty non-nil set, needsNewline", listed, needsNewline, err)
	}
}
