# spell

An embedded English word list for Go spell checkers: "is this word known",
"then what did they mean", and "remember this word for next time". Pure Go,
stdlib only, no files to install. The list is compiled into your binary.

```go
import "github.com/rohanthewiz/spell"

d, err := spell.Load("~/.config/myapp/dictionary.txt") // user files are optional
d.Known("recieve")          // false
d.Suggest("recieve", 5)     // [receive ...]
spell.AppendWord(path, "# myapp dictionary\n", "kubernetes")
d.Add("kubernetes")         // known now, without a reload
```

There is **no tokenizer**. Each program decides for itself which runs of
text are words, and asks the dictionary only about those:

| Consumer | Checks | Tokenizer lives in |
|---|---|---|
| [cats-todo](https://github.com/rohanthewiz/cats-todo) | prose in a prompt (skips paths, flags, `code`, CamelCase) | `internal/spell/spell.go` |
| [ced](https://github.com/rohanthewiz/ced) | Go struct-tag names (splits `userName`, `user_name`; accepts compounds) | `internal/spell/ident.go`, `structtag.go` |

## API

| | |
|---|---|
| `Load(userFiles...)` / `LoadWith(lists, userFiles...)` | Builds the dictionary from the embedded lists, then your compiled-in `List`s, then each user file that exists. An unreadable user file is skipped and reported: you get the dictionary *and* the error, so you can either keep going or refuse. |
| `New(words...)` | A dictionary holding exactly these words. Meant for tests. |
| `Known(w)` | Case-lenient lookup that also folds a possessive (`editor's`) and a curly apostrophe. |
| `Has(w)` | The same case-lenient lookup without the apostrophe folds, for compound splitters. |
| `Trusted(w)` | Whether `w` is a word somebody chose on purpose: a trusted `List`, a user file, or `Add`. |
| `Suggest(w, max)` | Up to `SuggestMax` (8) corrections, best first, in the case that was typed. |
| `Candidates(w)` | Everything within reach, ranked and uncapped, for callers that re-rank (e.g. for identifiers). |
| `Add(w)` | Teaches a loaded dictionary one word. Trusted. |
| `AppendWord(path, header, w)` | Appends a word to a user dictionary file and skips words already listed. Writes `header` only when it creates the file. |

### Two tiers of "known"

Every word in the list counts as spelled correctly. The **trusted** tier is
for callers that accept run-together words (`createdat`, `apikey`) by
splitting them into known pieces. SCOWL is full of three-letter words that
would let a typo split too (`pasword` = `pas` + `word`). So such a caller
can require each piece to be either a long list word or a trusted one. A
prose checker never needs to ask.

### Ranking

Suggestions are ranked by a weighted optimal-string-alignment distance. A
transposition (8) costs less than a substitution or an insertion/deletion
(10), and an apostrophe left out or put in costs least (4). So `teh` suggests
`the` and `dont` suggests `don't`. Words of up to four letters may be one
edit away; longer words may be two. Ties break on shared prefix, then
length, then alphabetically, so the order is the same on every call.

## Data

- `en_US.txt.gz`: SCOWL en_US, size 60, expanded from its hunspell affix
  rules into about 90k flat forms (250 KB gzipped). Redistributed under
  SCOWL's terms; see [LICENSE-SCOWL.txt](LICENSE-SCOWL.txt).
- `extra.txt`: everyday software vocabulary that SCOWL leaves out (`json`,
  `goroutine`, `refactor`, `worktree`, …). Keep it modest: project jargon
  belongs in a user dictionary.

User dictionary files have the same shape as `extra.txt`: one word per line,
with blank lines and `#` comments ignored.
