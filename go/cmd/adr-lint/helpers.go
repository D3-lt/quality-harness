package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	adrcheck "adrlint/checks/adr"
	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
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

// homeShown is home_shown (adr-lint 6886): a path under the home directory written with `~`.
func homeShown(env corpus.Env, p string) string {
	if !filepath.IsAbs(p) {
		return p
	}
	home := env.Getenv(corpus.GetenvIn{Name: "HOME"})
	if !home.Set || home.Value == "" {
		return p
	}
	homes := []string{home.Value}
	if r, err := env.Resolve(corpus.ResolveIn{Path: home.Value}); err == nil && r.Path != home.Value {
		homes = append(homes, r.Path)
	}
	for _, h := range homes {
		rel, err := filepath.Rel(h, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		if rel == "." {
			return "~"
		}
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

// gateIdentity is gate_identity: `adr-lint <version> (<plugin root>)`, the version read from the manifest beside the gate.
func gateIdentity(env corpus.Env) string {
	name, root := "adr-lint", ""
	if o := env.Getenv(corpus.GetenvIn{Name: "ADR_LINT_PLUGIN_ROOT"}); o.Set && o.Value != "" {
		root = o.Value
	} else if exe, err := os.Executable(); err == nil {
		name, root = filepath.Base(exe), filepath.Dir(filepath.Dir(exe))
	}
	manifest := filepath.Join(root, ".claude-plugin", "plugin.json")
	data, err := env.ReadFile(corpus.ReadFileIn{Path: manifest})
	var version string
	if err == nil {
		var m map[string]any
		if err = json.Unmarshal(data.Data, &m); err == nil {
			v, ok := m["version"]
			if !ok {
				err = errors.New("'version'")
			} else if s, isStr := v.(string); isStr {
				version = s
			} else {
				version = fmt.Sprint(v)
			}
		}
	}
	if err != nil {
		return fmt.Sprintf("%s (version unreadable: %s — %s)", name, homeShown(env, manifest), osReason(err))
	}
	return fmt.Sprintf("%s %s (%s)", name, version, homeShown(env, root))
}

// osReason is os_reason: the OS's words, capitalised as strerror is.
func osReason(err error) string {
	if errors.Is(err, corpus.ErrNotRegular) {
		return "not a regular file"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		s := errno.Error()
		return strings.ToUpper(s[:1]) + s[1:]
	}
	return err.Error()
}

// gitRoot is git_root (record.py 3722): a `.git` found along the path, else git's answer; "" for none.
func gitRoot(env corpus.Env, d string) string {
	start, err := filepath.Abs(d)
	if err != nil {
		return ""
	}
	for c := start; ; c = filepath.Dir(c) {
		if exists(env, filepath.Join(c, ".git")) {
			if r, err := env.Resolve(corpus.ResolveIn{Path: c}); err == nil {
				return r.Path
			}
			return c
		}
		if filepath.Dir(c) == c {
			break
		}
	}
	out, err := env.Git(corpus.GitIn{Dir: d, Args: []string{"rev-parse", "--show-toplevel"}})
	if err == nil && out.Code == 0 {
		return strings.TrimSpace(out.Stdout)
	}
	return ""
}

var (
	numberedRef  = regexp.MustCompile(`(?i)^ADR-[0-9]+`)
	specName     = regexp.MustCompile(`(?i)^spec[-_]?[` + textx.DigitClass + `]`)
	templatesDir = regexp.MustCompile(`(?i)^templates$`)
	recordDir    = regexp.MustCompile(`(?i)^(?:adrs?|decisions?)(?:[-_]archived?s?)?$|^archives?[-_](?:adrs?|decisions?|records?)$`)
	recordFile   = regexp.MustCompile(`(?i)^(?:adr[-_]?)?([0-9]{1,4})[-._]`)
	bareNumber   = regexp.MustCompile(`^[0-9]+$`)
	boldStatus   = regexp.MustCompile(`\*\*Status:\*\*`)
	recordSect   = regexp.MustCompile(`^##[` + hspace + `]+(?:[Cc][Oo][Nn][Tt][Ee][Xx][Tt]|[Dd][Ee][Cc][Ii][Ss][Ii][Oo][Nn])`)
	pyBareNumber = regexp.MustCompile(`^[` + textx.DigitClass + `]+$`)
	strictFromRe = regexp.MustCompile(`(?i)^(?:ADR-)?([0-9]+)$`)
)

type recognition struct {
	OK          bool
	Status      string
	HasStatus   bool
	Kept        bool
	Arm         string
	Bold, Head  bool
	StatusKnown bool
}

// hspace is Python's `[^\S\r\n]`: every whitespace but the two line ends.
const hspace = `\t\v\f\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// recordSection is _RECORD_SECTION.match(line): `## Context` or `## Decision`, not followed by a word character.
func recordSection(line string) bool {
	loc := recordSect.FindStringIndex(line)
	if loc == nil {
		return false
	}
	rest := line[loc[1]:]
	return rest == "" || !isWordASCII(rest[0])
}

// recordID is record_id(name) with no title (ADR-063): the id a file or directory name gives, ok=false for none.
func recordID(name string) (string, bool) { return checksio.RecordID(name) }

func relativeTo(p, base string) (string, bool) {
	p, base = filepath.Clean(p), filepath.Clean(base)
	if p == base {
		return ".", true
	}
	if rest, ok := strings.CutPrefix(p, strings.TrimRight(base, "/")+"/"); ok {
		return rest, true
	}
	return "", false
}

func dirParts(rel string) []string {
	d := filepath.ToSlash(filepath.Dir(rel))
	if d == "." || d == "" {
		return nil
	}
	return strings.Split(d, "/")
}

func realPath(env corpus.Env, p string) (string, bool) {
	r, err := env.Resolve(corpus.ResolveIn{Path: p})
	return r.Path, err == nil
}

// recordPlacement is record_placement(path, root) with the listed and spelled spellings beside it.
func recordPlacement(env corpus.Env, p, root string) (parts []string, name string, listed []string, spelled [][]string) {
	name = pyName(p)
	own := dirParts(p)
	if root == "" {
		return own, name, own, [][]string{own}
	}
	abs, _ := filepath.Abs(p)
	absRoot, _ := filepath.Abs(root)
	realRoot, okRoot := realPath(env, root)
	through, okThrough := "", false
	if rd, ok := realPath(env, filepath.Dir(abs)); ok {
		through, okThrough = rd+"/"+filepath.Base(abs), true
	}
	listedRel, haveListed := "", false
	cands := [][2]string{{absRoot, abs}, {realRoot, abs}}
	if okThrough && okRoot {
		cands = append([][2]string{{realRoot, through}}, cands...)
	}
	for _, c := range cands {
		if rel, ok := relativeTo(c[1], c[0]); ok {
			listedRel, haveListed = rel, true
			break
		}
	}
	listed = own
	if haveListed {
		listed = dirParts(listedRel)
	}
	for _, b := range []string{absRoot, realRoot} {
		if b == "" {
			continue
		}
		if rel, ok := relativeTo(abs, b); ok {
			spelled = append(spelled, dirParts(rel))
		}
	}
	if rp, ok := realPath(env, p); ok && okRoot {
		if rel, ok := relativeTo(rp, realRoot); ok {
			return dirParts(rel), filepath.Base(rel), listed, spelled
		}
	}
	if haveListed {
		return dirParts(listedRel), filepath.Base(listedRel), listed, spelled
	}
	return own, name, listed, spelled
}

// recognisedAsRecord is recognised_as_record (record.py 1113): path as the caller names it, root the git root ("" for none).
func recognisedAsRecord(env corpus.Env, path, text, root string) recognition {
	st := rows.RecordStatus(rows.StatusIn{Text: text})
	r := recognition{Status: st.Value, HasStatus: st.Found}
	placedDirs, placedName, listed, spelled := recordPlacement(env, path, root)
	r.Kept = keptWhereRecordsAre(placedDirs, placedName)
	all := append(append(append([]string(nil), listed...), placedDirs...), []string{}...)
	for _, s := range spelled {
		all = append(all, s...)
	}
	for _, p := range all {
		if strings.EqualFold(p, "templates") && isASCII(p) {
			r.Arm = "templates"
			return r
		}
	}
	name := pyName(path)
	if loc := numberedRef.FindString(name); loc != "" && (len(name) == len(loc) || !isWordASCII(name[len(loc)])) {
		r.OK, r.Arm = true, "canonical"
		return r
	}
	if specName.MatchString(name) {
		r.OK, r.Arm = true, "spec"
		return r
	}
	if strings.ToLower(name) == "readme.md" {
		r.Arm = "readme"
		return r
	}
	if !st.Found {
		return r
	}
	r.Bold, r.Head = discriminators(text)
	r.StatusKnown = rows.StatusKind(rows.WordIn{Value: st.Value}).Found
	r.OK = r.Head && (r.Kept || (r.Bold && r.StatusKnown))
	if r.OK {
		r.Arm = "content"
	}
	return r
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isWordASCII(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// keptWhereRecordsAre is _kept_where_records_are: under a record directory, never under `tasks/`, and not inside
// another record's own directory below it.
func keptWhereRecordsAre(dirs []string, name string) bool {
	for _, d := range dirs {
		if strings.ToLower(d) == "tasks" {
			return false
		}
	}
	own, haveOwn := recordID(name)
	for i, d := range dirs {
		if !recordDir.MatchString(d) {
			continue
		}
		another := false
		for _, below := range dirs[i+1:] {
			if pyBareNumber.MatchString(below) {
				continue
			}
			if id, ok := recordID(below); ok && !(haveOwn && id == own) {
				another = true
			}
		}
		if !another {
			return true
		}
	}
	return false
}

func discriminators(text string) (bold, heading bool) {
	for _, nl := range grammar.UnfencedNumbered(grammar.UnfencedIn{Lines: splitLineTexts(text), Document: true}).Lines {
		bold = bold || boldStatus.MatchString(nl.Line)
		heading = heading || recordSection(nl.Line)
		if bold && heading {
			break
		}
	}
	return
}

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
