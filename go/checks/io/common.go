package checksio

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/report"
	"adrlint/textx"
)

// World is everything outside: Env for files and git, Corpus for the shared git listing and HEAD blobs.
// Root is the git root as a slash path; every repository-relative path lives under it.
type World struct {
	Env    corpus.Env
	Corpus *corpus.Corpus
	Root   string
	Run    *Run // run-scoped memos; nil builds every answer afresh
	// Unlisted collects the directories a basename walk could not list; nil collects nothing.
	Unlisted *Unlisted
}

func (w World) abs(rel string) string { return path.Join(w.Root, rel) }

// Task is the part of Python's info dict (check_task, adr-lint 1738 and 2180) these checks read.
// Path is repository-relative; empty when the task has no file.
type Task struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`
	Text     string    `json:"text"`
	VLog     []string  `json:"vlog"`
	MLog     []string  `json:"mlog"`
	HasMLog  bool      `json:"has_mlog"`
	Human    bool      `json:"human"`
	AccAll   string    `json:"acc_all"`
	AccFirst string    `json:"acc_first"`
	Tests    []TestRef `json:"tests"`
	// RestsOn is **Rests-on:** when it is a list; RestsOnList false is "none or unreadable".
	RestsOn     []string `json:"rests_on"`
	RestsOnList bool     `json:"rests_on_list"`
}

// TestRef is one Tests-table row: the test name and the file cell.
type TestRef struct {
	Name string `json:"name"`
	Rel  string `json:"rel"`
}

func (t Task) fileName() string { return path.Base(t.Path) }

// pathName is Path(rel).name: the last component, "." and empty ones dropped.
func pathName(rel string) string {
	parts := strings.Split(rel, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] != "" && parts[i] != "." {
			return parts[i]
		}
	}
	return ""
}

// pySuffix is Path(name).suffix (pre-3.14 rules: a leading dot or a trailing dot is no suffix). TODO textx
func pySuffix(name string) string {
	i := strings.LastIndex(name, ".")
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return name[i:]
}

func pyStem(name string) string { return strings.TrimSuffix(name, pySuffix(name)) }

// ---- text helpers. TODO textx ----

const sp = `\t\n\v\f\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// hsp is `[^\S\r\n]`.
const hsp = `\t\v\f\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func pyStrip(s string) string { return strings.TrimFunc(s, textx.IsSpace) }

func pyFields(s string) []string { return strings.FieldsFunc(s, textx.IsSpace) }

func splitlines(s string) []string { return textx.Splitlines(textx.SplitlinesIn{Text: s}).Lines }

func clipped(s string, width int) string {
	return textx.Clipped(textx.ClippedIn{Text: s, Width: width}).Text
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// digitsValue is int() of a run of Unicode decimal digits, capped: anything past 15 digits is huge.
func digitsValue(s string) int {
	n := 0
	count := 0
	for _, r := range s {
		start := r
		for unicode.Is(unicode.Nd, start-1) {
			start--
		}
		n = n*10 + int(r-start)%10
		count++
		if count > 15 {
			return 1 << 60
		}
	}
	return n
}

// wordAfter reports whether the rune at s[i:] is a \w (so `\b` does not hold after a \w).
func wordAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return textx.IsWord(r)
}

// startsNoneWord is re.match(r"none\b", v, re.I).
func startsNoneWord(v string) bool {
	if len(v) < 4 || !strings.EqualFold(v[:4], "none") {
		return false
	}
	return !wordAt(v, 4)
}

func validUTF8(b []byte) bool { return utf8.Valid(b) }

// pyIntString is str(int(s)) for a run of Unicode decimal digits.
func pyIntString(s string) string {
	var b strings.Builder
	for _, r := range s {
		start := r
		for unicode.Is(unicode.Nd, start-1) {
			start--
		}
		b.WriteByte(byte('0' + int(r-start)%10))
	}
	if out := strings.TrimLeft(b.String(), "0"); out != "" {
		return out
	}
	return "0"
}

func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

func (w World) readText(rel string) (string, error) {
	out, err := w.Env.ReadFile(corpus.ReadFileIn{Path: w.abs(rel)})
	if err != nil {
		return "", err
	}
	return universalNewlines(corpus.DecodeReplace(out.Data)), nil
}

func (w World) git(args ...string) (corpus.GitOut, bool) {
	if w.Root == "" {
		return corpus.GitOut{}, false
	}
	out, err := w.Env.Git(corpus.GitIn{Dir: w.Root, Args: args})
	return out, err == nil
}

func collector(f *report.Findings) *report.Findings {
	if f == nil {
		return &report.Findings{}
	}
	return f
}

// section is sections_of(text).get(name, []) : the last section of that heading, nil when absent.
func section(text, name string) []string {
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		if s.Heading == name {
			return s.Lines
		}
	}
	return nil
}

func sectionOK(text, name string) ([]string, bool) {
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		if s.Heading == name {
			return s.Lines, true
		}
	}
	return nil, false
}

func headerVal(text, name string) (string, bool) {
	o := grammar.HeaderVal(grammar.HeaderValIn{Text: text, Name: name})
	return o.Value, o.Found
}

func reMust(parts ...string) *regexp.Regexp { return regexp.MustCompile(strings.Join(parts, "")) }
