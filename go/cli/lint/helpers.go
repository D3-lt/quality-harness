package lint

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	adrcheck "adrlint/checks/adr"
	"adrlint/corpus"
	"adrlint/report"
	"adrlint/textx"
)

func splitLineTexts(text string) []string {
	var out []string
	for _, l := range textx.SplitLines(textx.SplitLinesIn{Text: text}).Lines {
		out = append(out, l.Text)
	}
	return out
}

var (
	strictFromRe = regexp.MustCompile(`(?i)^(?:ADR-)?([0-9]+)$`)
)

// notRecognisedBecause is _not_recognised_because (adr-lint 7080).
func notRecognisedBecause(r recognition) []string {
	switch r.Arm {
	case "templates":
		return []string{"it sits under a `templates` directory, as listed or where its real path lands, and a template is never a record"}
	case "readme":
		return []string{"it is named README.md, a catalog, which is never a record by its content"}
	}
	var lacks []string
	switch {
	case !r.HasStatus:
		lacks = append(lacks, "no Status line")
	case !r.Bold && !r.Kept:
		lacks = append(lacks, "a Status other than `**Status:**`, outside an `adr` or `decisions` directory")
	case !r.StatusKnown:
		lacks = append(lacks, fmt.Sprintf("its Status `%s` is not a status any reader acts on (Accepted, Active, Proposed, Draft, Rejected, Superseded, Withdrawn or Deprecated)", textx.Clipped(textx.ClippedIn{Text: r.Status, Width: 40}).Text))
	}
	if !r.Head {
		lacks = append(lacks, "no `## Context` or `## Decision` heading")
	}
	if len(lacks) == 0 {
		return []string{"nothing a record needs is missing, yet it was not read as one"}
	}
	return lacks
}

// addChecks puts a text check's findings into the collector the way Python's check appends them: a blocking
// message goes through errors.append (so strictFrom demotes it), advice through advise.
func addChecks(errs *report.Findings, blocking, advice []string) {
	for _, b := range blocking {
		errs.Append(b)
	}
	for _, a := range advice {
		errs.Advise(a)
	}
}

// strictFrom is strict_from_number (adr-lint 6813). The cutoff, or false when none is in effect.
func strictFrom(env corpus.Env, root string, errs *report.Findings) (int, bool) {
	if root == "" {
		return 0, false
	}
	config := filepath.Join(root, ".quality-harness.json")
	st, err := env.Stat(corpus.StatIn{Path: config})
	if err != nil {
		return 0, false
	}
	if !st.IsRegular && !st.IsDir {
		errs.Advise(".quality-harness.json could not be read (not a regular file); strictFrom is not in effect and every record is checked in full")
		return 0, false
	}
	data, err := env.ReadFile(corpus.ReadFileIn{Path: config})
	var cfg map[string]any
	if err == nil {
		err = json.Unmarshal(data.Data, &cfg)
	}
	if err != nil {
		kind := "Exception"
		if _, ok := err.(*json.SyntaxError); ok {
			kind = "JSONDecodeError"
		} else if errors.Is(err, syscall.EISDIR) {
			kind = "IsADirectoryError"
		}
		errs.Advise(".quality-harness.json could not be read (" + kind + "); strictFrom is not in effect and every record is checked in full")
		return 0, false
	}
	v, ok := cfg["strictFrom"]
	if !ok || v == nil {
		return 0, false
	}
	shown := fmt.Sprint(v)
	if s, isStr := v.(string); isStr {
		shown = s
	}
	m := strictFromRe.FindStringSubmatch(strings.TrimSpace(shown))
	if m == nil {
		repr := fmt.Sprint(v)
		if s, isStr := v.(string); isStr {
			repr = "'" + s + "'"
		}
		errs.Advise(fmt.Sprintf(".quality-harness.json: strictFrom=%s names no ADR number; write it as `ADR-0012` or `12`. Every record is checked in full.", repr))
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

// adrNumber is adr_number (6866): the title's number, else the name's; none when the two disagree.
func adrNumber(name, text string) (int, bool) {
	n := adrcheck.Numbers(adrcheck.NumbersIn{Name: name, Text: text})
	switch {
	case n.HaveTitle && n.HaveName && n.TitleN != n.NameN:
		return 0, false
	case n.HaveTitle:
		return n.TitleN, true
	case n.HaveName:
		return n.NameN, true
	}
	return 0, false
}

// titleLine is title_line (record.py 884); "" is None.
func titleLine(text string) string {
	return adrcheck.TitleLine(adrcheck.TitleLineIn{Text: text}).Line
}

// readNamed is Path.read_text(errors="replace"): invalid bytes become U+FFFD and CRLF and lone CR become LF, once, where
// the record, its tasks and its README enter the read model.
func readNamed(b []byte) string {
	return strings.ReplaceAll(strings.ReplaceAll(corpus.DecodeReplace(b), "\r\n", "\n"), "\r", "\n")
}
