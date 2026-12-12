// Package recordfs holds what a gate needs to place a record on disk: whether a file is read as a record, where its
// git root is, how a path and an OS error are shown, and the gate's own identity line. adr-lint and adr-next share it.
package recordfs

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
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
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		if rel == "." {
			return "~"
		}
		return "~/" + filepath.ToSlash(rel)
	}
	return p
}

// gateIdentity is gate_identity: `<tool> <version> (<plugin root>)`, the version read from the manifest beside the gate.
func gateIdentity(env corpus.Env, tool, exe string) string {
	name, root := tool, ""
	if o := env.Getenv(corpus.GetenvIn{Name: "ADR_LINT_PLUGIN_ROOT"}); o.Set && o.Value != "" {
		root = o.Value
	} else if exe != "" {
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
)

// Recognition is what recognised_as_record found: whether the file is read as a record, by which arm, and the
// discriminators a refusal names.
type Recognition struct {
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
	rel, err := filepath.Rel(base, p)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return rel, true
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
		through, okThrough = filepath.Join(rd, filepath.Base(abs)), true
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
func recognisedAsRecord(env corpus.Env, path, text, root string) Recognition {
	st := rows.RecordStatus(rows.StatusIn{Text: text})
	r := Recognition{Status: st.Value, HasStatus: st.Found}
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
	// A missing Status is one reason to reject the file. The diagnostic
	// must still distinguish a real heading from one in a fenced example.
	r.Bold, r.Head = discriminators(text)
	if !st.Found {
		return r
	}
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
