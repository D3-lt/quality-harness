package checksio

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"adrlint/checks"
	"adrlint/corpus"
	"adrlint/report"
	"adrlint/textx"
)

var (
	qualifiedDepRe = reMust(`(?i)^ADR[-`, sp, `]?0*(\p{Nd}{1,4})[-/](T\p{Nd}+)$`)
	titleHeadRe    = regexp.MustCompile(`^#[` + sp + `]+`)
	taskWordRe     = regexp.MustCompile(`^Task[` + sp + `]+`)
	invalidatesRe  = regexp.MustCompile(`(?i)ADR-\p{Nd}{1,4}`)
)

func isASCIIAlnum(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// stemTaskID is _STEM_TASK_ID.search: `(?<![A-Za-z0-9])T\d+(?![A-Za-z0-9])`, re.I. TODO grammar
func stemTaskID(s string) (string, bool) {
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != 'T' && rs[i] != 't' || (i > 0 && isASCIIAlnum(rs[i-1])) {
			continue
		}
		j := i + 1
		for j < len(rs) && unicode.Is(unicode.Nd, rs[j]) {
			j++
		}
		for e := j; e > i+1; e-- {
			if e == len(rs) || !isASCIIAlnum(rs[e]) {
				return string(rs[i:e]), true
			}
		}
	}
	return "", false
}

// taskTitleID is TASK_TITLE_ID.match(text): `^#\s+(?:Task\s+)?\S*?(T\d+)\b`. TODO grammar
func taskTitleID(text string) (string, bool) {
	head := titleHeadRe.FindString(text)
	if head == "" {
		return "", false
	}
	rest := text[len(head):]
	variants := []string{rest}
	if t := taskWordRe.FindString(rest); t != "" {
		variants = []string{rest[len(t):], rest}
	}
	for _, v := range variants {
		for i := 0; i <= len(v); {
			if i < len(v) && v[i] == 'T' {
				j := i + 1
				for j < len(v) {
					r, n := utf8.DecodeRuneInString(v[j:])
					if !unicode.Is(unicode.Nd, r) {
						break
					}
					j += n
				}
				if j > i+1 && !wordAt(v, j) {
					return v[i:j], true
				}
			}
			if i == len(v) {
				break
			}
			r, n := utf8.DecodeRuneInString(v[i:])
			if textx.IsSpace(r) {
				break
			}
			i += n
		}
	}
	return "", false
}

// stemTID is stem_task_id(path): `(T\d+)(?!\d)` at the start of the stem.
func stemTID(stem string) (string, bool) {
	if stem == "" || (stem[0] != 'T' && stem[0] != 't') {
		return "", false
	}
	j := 1
	for j < len(stem) {
		r, n := utf8.DecodeRuneInString(stem[j:])
		if !unicode.Is(unicode.Nd, r) {
			break
		}
		j += n
	}
	if j == 1 {
		return "", false
	}
	return strings.ToUpper(stem[:j]), true
}

// taskKey is task_key(path, text): the first T<n> of the name, else the title's, else the stem's.
func taskKey(name, text string) string {
	stem := pyStem(name)
	if m, ok := stemTaskID(stem); ok {
		return strings.ToUpper(m)
	}
	if m, ok := taskTitleID(text); ok {
		return strings.ToUpper(m)
	}
	if m, ok := stemTID(stem); ok {
		return m
	}
	return ""
}

// splitQualified is the qualified half of split_dependencies(value).
func splitQualified(value string) []string {
	v := strings.ToLower(pyStrip(value))
	if value == "" || v == "none" || v == `"none"` {
		return nil
	}
	var out []string
	for _, p := range strings.Split(value, ",") {
		if part := pyStrip(p); part != "" && qualifiedDepRe.MatchString(part) {
			out = append(out, part)
		}
	}
	return out
}

var noneWordRe = reMust(`(?i)^(?:none|nothing)`)

func invalidatesToken(value string) string {
	if value == "" {
		return ""
	}
	if m := noneWordRe.FindString(value); m != "" && !wordAt(value, len(m)) {
		return ""
	}
	for _, loc := range invalidatesRe.FindAllStringIndex(value, -1) {
		before := false
		if loc[0] > 0 {
			r, _ := utf8.DecodeLastRuneInString(value[:loc[0]])
			before = textx.IsWord(r)
		}
		if !before && !wordAt(value, loc[1]) {
			return value[loc[0]:loc[1]]
		}
	}
	return ""
}

func zfill3(s string) string {
	for n := utf8.RuneCountInString(s); n < 3; n++ {
		s = "0" + s
	}
	return s
}

// CyclesIn is check_cross_record_cycles' input. CorpusDir is repository-relative, no trailing slash.
type CyclesIn struct {
	World     World
	Records   Records
	CorpusDir string
	Errors    *report.Findings
}

// CyclesOut returns the collector.
type CyclesOut struct{ Findings *report.Findings }

// CheckCrossRecordCycles is check_cross_record_cycles (adr-lint 2363): a dependency cycle that exists only in the
// union of records. Only cross-record edges are added; a local cycle is check_dag's finding.
func CheckCrossRecordCycles(in CyclesIn) CyclesOut {
	errs := collector(in.Errors)
	w := in.World
	recs := in.Records.RecordFiles(RecordFilesIn{CorpusDir: in.CorpusDir})
	if !recs.OK {
		errs.Advise("cross-record dependency cycles were NOT checked: this corpus could not be listed from git, or a record in it could not be read. This is 'I could not look', not 'there is no cycle'")
		return CyclesOut{Findings: errs}
	}
	var edges []checks.Edge
	nodes := map[string]bool{}
	var unread []string
	shown := func(rel string) string {
		if strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
			return path.Base(rel)
		}
		return rel
	}
	for _, rec := range recs.Files {
		tasksDir := path.Join(in.CorpusDir, strings.TrimSuffix(rec.Name, path.Ext(rec.Name)), "tasks")
		if st, err := w.Env.Stat(corpus.StatIn{Path: w.abs(tasksDir)}); err != nil || !st.IsDir {
			continue
		}
		here := zfill3(fmt.Sprint(rec.Number))
		listing, err := w.Env.ListDir(corpus.ListDirIn{Path: w.abs(tasksDir)})
		if err != nil {
			continue
		}
		var names []string
		for _, e := range listing.Entries {
			if strings.HasSuffix(e.Name, ".md") {
				names = append(names, e.Name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if strings.ToLower(name) == "readme.md" {
				continue
			}
			rel := path.Join(tasksDir, name)
			if st, err := w.Env.Stat(corpus.StatIn{Path: w.abs(rel)}); err == nil && !st.IsRegular {
				if _, ok := stemTaskID(pyStem(name)); ok {
					unread = append(unread, fmt.Sprintf("`%s`: not a regular file", shown(rel)))
				}
				continue
			}
			text, err := w.readText(rel)
			if err != nil {
				unread = append(unread, fmt.Sprintf("`%s`: %s", shown(rel), osReason(err)))
				continue
			}
			local := taskKey(name, text)
			if local == "" {
				continue
			}
			node := here + "-" + local
			nodes[node] = true
			dep, _ := headerVal(text, "Depends-on")
			for _, pointer := range splitQualified(dep) {
				m := qualifiedDepRe.FindStringSubmatch(pointer)
				target := zfill3(m[1]) + "-" + strings.ToUpper(m[2])
				nodes[target] = true
				edges = append(edges, checks.Edge{A: node, B: target, Reason: node + " depends on " + target})
			}
		}
	}
	if len(unread) > 0 {
		errs.Advise(fmt.Sprintf("cross-record dependency cycles were checked without %d task file(s) that could not be read (%s): a cycle through them is UNPROVEN, not absent", len(unread), strings.Join(unread, "; ")))
	}
	var sorted []string
	for n := range nodes {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	if cycle := checks.FindCycle(checks.FindCycleIn{Edges: edges, Nodes: sorted}).Cycle; cycle != nil {
		var parts []string
		for _, n := range cycle {
			parts = append(parts, "ADR-"+n)
		}
		errs.Append("cross-record dependency cycle: " + strings.Join(parts, " → "))
	}
	return CyclesOut{Findings: errs}
}
