package checksio

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"adrlint/corpus"
	"adrlint/report"
	"adrlint/textx"
)

var jsSpace = string([]rune{9, 10, 11, 12, 13, 32, 0xa0, 0x1680, 0x2000, 0x2001, 0x2002, 0x2003, 0x2004, 0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff})

var (
	fileExtensionRe = reMust(`\.[A-Za-z][A-Za-z0-9]{0,5}$`)
	lineSuffixRe    = reMust(`:\p{Nd}+$`)
	sectionFragRe   = reMust(`§[`, sp, `]*(\p{Nd}+)`)
	adrNumberRe     = reMust(`(?i)^ADR-0*(\p{Nd}{1,4})`)
	adrDigitRe      = reMust(`(?i)^ADR-\p{Nd}`)
	driveRe         = reMust(`^[A-Za-z]:`)
	declTokenRe     = reMust("`([^`]+)`|([^", sp, `,]+)`)
	backtickRuns    = reMust("`([^`]*)`")
)

// leavesTheTree is leaves_the_tree(pointer).
func leavesTheTree(pointer string) bool {
	normal := strings.ReplaceAll(pointer, "\\", "/")
	return strings.HasPrefix(normal, "/") || contains(strings.Split(normal, "/"), "..") || driveRe.MatchString(pointer)
}

func firstRune(s string) string {
	if s == "" {
		return ""
	}
	_, n := utf8.DecodeRuneInString(s)
	return s[:n]
}

func startsAngleOrParen(s string) bool { r := firstRune(s); return r == "<" || r == "(" }

// splitPointerList is _split_pointer_list: a backticked span is one item, commas inside included.
func splitPointerList(value string) []string {
	var parts, rest []string
	pos := 0
	for _, loc := range backtickRuns.FindAllStringSubmatchIndex(value, -1) {
		rest = append(rest, value[pos:loc[0]])
		parts = append(parts, pyStrip(value[loc[2]:loc[3]]))
		pos = loc[1]
	}
	rest = append(rest, value[pos:])
	for _, p := range strings.Split(strings.Join(rest, ","), ",") {
		parts = append(parts, pyStrip(p))
	}
	var out []string
	for _, p := range parts {
		if p != "" && !startsAngleOrParen(p) {
			out = append(out, p)
		}
	}
	return out
}

func governsDeclarations(text string) []string {
	raw, ok := headerVal(text, "Governs")
	if !ok {
		return nil
	}
	value := pyStrip(raw)
	if value == "" || startsNoneWord(value) {
		return nil
	}
	var found []string
	for _, m := range declTokenRe.FindAllStringSubmatch(value, -1) {
		item := m[1]
		if item == "" {
			item = m[2]
		}
		item = pyStrip(item)
		if item != "" && !startsAngleOrParen(item) {
			found = append(found, item)
		}
	}
	return found
}

func crossReferencePointers(text string) []string {
	raw, ok := headerVal(text, "Cross-references")
	if !ok {
		return nil
	}
	value := pyStrip(raw)
	if value == "" || startsNoneWord(value) {
		return nil
	}
	return splitPointerList(value)
}

// invalidatesPointer is invalidates_pointer(text): the leading token only, or "".
func invalidatesPointer(text string) string {
	raw, ok := headerVal(text, "Invalidates")
	if !ok {
		return ""
	}
	return invalidatesToken(pyStrip(raw))
}

// enforcementPointers is enforcement_pointers(text).
func enforcementPointers(text string) []string {
	raw, ok := headerVal(text, "Enforced-by")
	if !ok {
		return nil
	}
	value := pyStrip(raw)
	if value == "" || startsNoneWord(value) {
		return nil
	}
	var parts []string
	var outside strings.Builder
	pos := 0
	for _, loc := range backtickRuns.FindAllStringSubmatchIndex(value, -1) {
		outside.WriteString(value[pos:loc[0]] + "\x00")
		parts = append(parts, pyStrip(value[loc[2]:loc[3]]))
		pos = loc[1]
	}
	outside.WriteString(value[pos:])
	parts = append(parts, listedOutside(outside.String())...)
	var out []string
	for _, p := range parts {
		if p != "" && !startsAngleOrParen(p) {
			out = append(out, p)
		}
	}
	return out
}

func listedOutside(outside string) []string {
	var kept strings.Builder
	depth := 0
	for _, ch := range outside {
		switch {
		case ch == '(':
			depth++
		case ch == ')':
			if depth > 0 {
				depth--
			}
		case depth == 0:
			kept.WriteRune(ch)
		}
	}
	text := kept.String()
	for i, r := range text {
		if r == '.' {
			next, _ := utf8.DecodeRuneInString(text[i+1:])
			if i+1 == len(text) || strings.ContainsRune(jsSpace, next) {
				text = text[:i]
				break
			}
		}
	}
	var out []string
	for _, p := range strings.Split(text, ",") {
		if !strings.Contains(p, "\x00") {
			out = append(out, strings.Trim(p, jsSpace))
		}
	}
	return out
}

func globToRegexp(pattern string) *regexp.Regexp {
	normal := strings.ReplaceAll(pattern, "\\", "/")
	normal = strings.TrimPrefix(normal, "./")
	rs := []rune(normal)
	var src strings.Builder
	src.WriteString("^")
	for i := 0; i < len(rs); {
		switch ch := rs[i]; {
		case ch == '*':
			if i+1 < len(rs) && rs[i+1] == '*' {
				src.WriteString(".*")
				if i+2 < len(rs) && rs[i+2] == '/' {
					i += 3
				} else {
					i += 2
				}
				continue
			}
			src.WriteString("[^/]*")
		case ch == '?':
			src.WriteString("[^/]")
		default:
			src.WriteString(regexp.QuoteMeta(string(ch)))
		}
		i++
	}
	re, err := regexp.Compile("(?i)" + src.String() + "$")
	if err != nil {
		return nil
	}
	return re
}

// declarationMatcher is path_matches_declaration(candidate, declaration) with the declaration read once: a glob is
// compiled once, however many tracked files are asked.
func declarationMatcher(declaration string) func(candidate string) bool {
	declared := strings.TrimRight(strings.TrimPrefix(strings.ReplaceAll(declaration, "\\", "/"), "./"), "/")
	if declared == "" {
		return func(string) bool { return false }
	}
	if strings.ContainsAny(declared, "*?") {
		m := globToRegexp(declared)
		return func(candidate string) bool {
			return m != nil && m.MatchString(strings.TrimPrefix(strings.ReplaceAll(candidate, "\\", "/"), "./"))
		}
	}
	prefix := declared + "/"
	return func(candidate string) bool {
		file := strings.TrimPrefix(strings.ReplaceAll(candidate, "\\", "/"), "./")
		return file == declared || strings.HasPrefix(file, prefix)
	}
}

func withoutLineSuffix(p string) string { return lineSuffixRe.ReplaceAllString(p, "") }

func looksLikeAPath(pointer string) bool {
	if strings.HasPrefix(pointer, "§") {
		return false
	}
	cited := strings.ReplaceAll(withoutLineSuffix(pointer), "\\", "/")
	return strings.Contains(cited, "/") && fileExtensionRe.MatchString(cited)
}

type fragment struct {
	path   string
	number int
}

func sectionFragments(pointers []string) []fragment {
	var pairs []fragment
	current := ""
	for _, pointer := range pointers {
		head := ""
		if f := pyFields(pointer); len(f) > 0 {
			head = strings.Trim(f[0], "`,")
		}
		if head != "" && looksLikeAPath(head) && !leavesTheTree(head) {
			current = head
		}
		if current != "" {
			for _, m := range sectionFragRe.FindAllStringSubmatch(pointer, -1) {
				pairs = append(pairs, fragment{current, digitsValue(m[1])})
			}
		}
	}
	return pairs
}

// sectionHeading is the heading that numbers section number (has_section's pattern).
func sectionHeading(number int) *regexp.Regexp {
	return reMust(`(?m)^#{1,6}[`, sp, `]+0*`, fmt.Sprint(number))
}

// hasSection is has_section(text, number): a heading that numbers the section.
func hasSection(text string, heading *regexp.Regexp) bool {
	for _, loc := range heading.FindAllStringIndex(text, -1) {
		if !wordAt(text, loc[1]) {
			return true
		}
	}
	return false
}

// recordNumber is resolve_record_number: 1 yes, 0 no, -1 could not look.
func recordNumber(in PointersIn, pointer string) int {
	m := adrNumberRe.FindStringSubmatch(pointer)
	if m == nil {
		return 0
	}
	recs := in.Records.RecordFiles(RecordFilesIn{CorpusDir: in.CorpusDir})
	if !recs.OK {
		return -1
	}
	n := digitsValue(m[1])
	for _, r := range recs.Files {
		if r.Number == n {
			return 1
		}
	}
	for _, a := range in.Records.ArchivedNumbers(RecordFilesIn{CorpusDir: in.CorpusDir}).Numbers {
		if a == n {
			return 1
		}
	}
	return 0
}

// PointersIn is check_pointers' input. Name is the record's file name, Text its text.
type PointersIn struct {
	World     World
	Records   Records
	CorpusDir string
	Name      string
	Text      string
	Errors    *report.Findings
}

// PointersOut returns the collector.
type PointersOut struct{ Findings *report.Findings }

// CheckPointers is check_pointers (adr-lint 4923): advise when Governs, Cross-references or Invalidates name nothing.
func CheckPointers(in PointersIn) PointersOut {
	errs := collector(in.Errors)
	tracked := in.World.Corpus.Tracked()
	if !tracked.OK {
		errs.Advise(in.Name + ": could not list the files git tracks, so `Governs:`, `Cross-references:` and `Invalidates:` were NOT resolved. This is 'I could not look', not 'those pointers name nothing'")
		return PointersOut{Findings: errs}
	}
	anyMatch := func(decl string) bool {
		matches := declarationMatcher(decl)
		for _, f := range tracked.Paths {
			if matches(f) {
				return true
			}
		}
		return false
	}
	for _, decl := range governsDeclarations(in.Text) {
		if leavesTheTree(decl) {
			errs.Advise(fmt.Sprintf("%s: Governs: declares `%s`, which points outside the repository — a decision cannot own a path it does not contain", in.Name, decl))
		} else if !anyMatch(decl) {
			errs.Advise(fmt.Sprintf("%s: Governs: declares `%s`, which no tracked file matches — the decision governs nothing, and `adr-context` will answer 'none governs' for the code it was written about", in.Name, decl))
		}
	}
	cross := crossReferencePointers(in.Text)
	for _, pointer := range cross {
		head := ""
		if f := pyFields(pointer); len(f) > 0 {
			head = strings.Trim(f[0], "`,")
		}
		if head == "" {
			continue
		}
		if adrDigitRe.MatchString(head) {
			if recordNumber(in, head) == 0 {
				errs.Advise(fmt.Sprintf("%s: Cross-references: cites `%s`, which is not a record in this corpus", in.Name, head))
			}
		} else if looksLikeAPath(head) && !leavesTheTree(head) {
			if !anyMatch(withoutLineSuffix(head)) {
				errs.Advise(fmt.Sprintf("%s: Cross-references: cites `%s`, which no tracked file matches", in.Name, head))
			}
		}
	}
	headings := map[int]*regexp.Regexp{}
	heading := func(number int) *regexp.Regexp {
		if h, ok := headings[number]; ok {
			return h
		}
		h := sectionHeading(number)
		headings[number] = h
		return h
	}
	for _, fr := range sectionFragments(cross) {
		if !anyMatch(fr.path) {
			continue
		}
		body, err := in.World.readText(path.Clean(fr.path))
		if err != nil {
			errs.Advise(fmt.Sprintf("%s: Cross-references: cites `%s §%d`, which was NOT resolved — that file is tracked but could not be read from here. This is 'I could not look', not 'the section is missing'", in.Name, fr.path, fr.number))
		} else if !hasSection(body, heading(fr.number)) {
			errs.Advise(fmt.Sprintf("%s: Cross-references: cites `%s §%d`, but that file has no heading numbering section %d", in.Name, fr.path, fr.number, fr.number))
		}
	}
	if inv := invalidatesPointer(in.Text); inv != "" && recordNumber(in, inv) == 0 {
		errs.Advise(fmt.Sprintf("%s: Invalidates: names `%s`, which is not a record in this corpus — a decision cannot invalidate one that was never written", in.Name, inv))
	}
	return PointersOut{Findings: errs}
}

// ---- test files and enforcement ----

type testFile struct {
	Abs   string
	Rel   string // relative to the root when inside it, else Abs
	IsDir bool
}

func (w World) relOf(abs string) string {
	if r, ok := strings.CutPrefix(abs, w.Root+"/"); ok {
		return r
	}
	return abs
}

func (w World) absOf(rel string) string {
	if strings.HasPrefix(rel, "/") {
		return rel
	}
	return path.Join(w.Root, rel)
}

// resolveTestFile is resolve_test_file(root, rel, tracked): the file a Tests row names, or ok=false.
// With no git listing Python walks the disk; that walk is not ported (TODO record: walk).
func (w World) resolveTestFile(rel string) (testFile, bool) {
	direct := w.absOf(rel)
	if st, err := w.Env.Stat(corpus.StatIn{Path: direct}); err == nil {
		return testFile{direct, w.relOf(direct), st.IsDir}, true
	}
	base := pathName(rel)
	if base == "" || base == "." || base == "/" {
		return testFile{}, false
	}
	tracked := w.Corpus.Tracked()
	if !tracked.OK {
		// git could not list: the walk is the one listing left (a directory it could not list is said beside the verdict)
		var found []string
		for _, q := range w.walkNamed(base, w.Unlisted) {
			if st, err := w.Env.Stat(corpus.StatIn{Path: q}); err != nil || !st.IsRegular {
				continue
			}
			if strings.Contains(q, ".git/") || strings.Contains(q, "/node_modules/") || strings.Contains(q, "/target/") || strings.Contains(q, "/vendor/") {
				continue
			}
			found = append(found, q)
		}
		if len(found) != 1 {
			return testFile{}, false
		}
		return testFile{found[0], w.relOf(found[0]), false}, true
	}
	var hits []string
	for _, p := range tracked.Paths {
		if p[strings.LastIndex(p, "/")+1:] != base {
			continue
		}
		slashed := "/" + p
		if strings.Contains(slashed, ".git/") || strings.Contains(slashed, "/node_modules/") || strings.Contains(slashed, "/target/") || strings.Contains(slashed, "/vendor/") {
			continue
		}
		hits = append(hits, w.abs(p))
	}
	sort.Strings(hits)
	if len(hits) != 1 {
		return testFile{}, false
	}
	if st, err := w.Env.Stat(corpus.StatIn{Path: hits[0]}); err != nil || !st.IsRegular {
		return testFile{}, false
	}
	return testFile{hits[0], w.relOf(hits[0]), false}, true
}

// readTestSource is read_test_source(f): the text, or ok=false when it is not UTF-8.
func (w World) readTestSource(f testFile) (string, bool) {
	out, err := w.Env.ReadFile(corpus.ReadFileIn{Path: f.Abs})
	if err != nil {
		return "", false
	}
	// Read through the caller's Env even on a hit: every task's input recorder
	// must see the file. Reuse just the validated text of identical bytes.
	run := w.Run
	if run != nil {
		run.sourceMu.Lock()
		defer run.sourceMu.Unlock()
		if text, ok := run.sources[string(out.Data)]; ok {
			return text, true
		}
	}
	if !utf8.Valid(out.Data) {
		return "", false
	}
	raw := string(out.Data)
	text := universalNewlines(raw)
	if run != nil {
		if run.sources == nil {
			run.sources = make(map[string]string)
		}
		run.sources[raw] = text
	}
	return text, true
}

func looksLikeATest(f testFile) bool {
	for _, part := range strings.Split(f.Abs, "/") {
		switch strings.ToLower(part) {
		case "test", "tests", "spec", "specs", "__tests__":
			return true
		}
	}
	name := strings.ToLower(pathName(f.Abs))
	return strings.Contains(name, "test") || strings.Contains(name, "spec")
}

var entryFields = []struct {
	name  string
	holds func(v any, present bool) bool
}{
	{"file", func(v any, _ bool) bool { _, ok := v.(string); return ok }},
	{"from", func(v any, _ bool) bool { _, ok := v.(string); return ok }},
	{"to", func(v any, _ bool) bool { _, ok := v.(string); return ok }},
	{"tests", func(v any, _ bool) bool {
		l, ok := v.([]any)
		for _, x := range l {
			if _, s := x.(string); !s {
				return false
			}
		}
		return ok
	}},
	{"only", func(v any, present bool) bool { _, ok := v.(string); return !present || ok }},
}

// mutationLabels is mutation_labels(root, tracked): the labels, or why they could not be read. TODO: a JSON
// syntax error says Go's words, where Python says its own. The catalogue is a function of the repo, and every
// record's pointer and enforcement checks ask for it: built once per Run (perf.md change 2), only read after.
func (w World) mutationLabels() (map[string]bool, string) {
	if w.Run == nil {
		return w.buildMutationLabels()
	}
	w.Run.labelsOnce.Do(func() { w.Run.labels, w.Run.labelsWhy = w.buildMutationLabels() })
	return w.Run.labels, w.Run.labelsWhy
}

func (w World) buildMutationLabels() (map[string]bool, string) {
	type cat struct{ rel, abs string }
	var files []cat
	single := w.abs("tests/mutations.json")
	if st, err := w.Env.Stat(corpus.StatIn{Path: single}); err == nil && st.IsRegular {
		files = append(files, cat{"tests/mutations.json", single})
	}
	if st, err := w.Env.Stat(corpus.StatIn{Path: w.abs("tests/mutations")}); err == nil && st.IsDir {
		tracked := w.Corpus.Tracked()
		if !tracked.OK {
			return nil, "tests/mutations/ could not be listed (git did not answer)"
		}
		for _, rel := range tracked.Paths {
			if !strings.HasPrefix(rel, "tests/mutations/") || !strings.HasSuffix(rel, ".json") {
				continue
			}
			st, err := w.Env.Stat(corpus.StatIn{Path: w.abs(rel)})
			if err != nil && !w.lexists(rel) {
				continue // listed and deleted from the checkout: gone, as `git ls-files --deleted` makes it
			}
			if err != nil || !st.IsRegular {
				return nil, rel + " could not be read as a catalogue (git lists it and it is not a regular file here)"
			}
			files = append(files, cat{rel, w.abs(rel)})
		}
	}
	strict := false
	for _, f := range files {
		strict = strict || f.rel != "tests/mutations.json"
	}
	labels := map[string]bool{}
	seen := map[string]string{}
	for _, f := range files {
		out, err := w.Env.ReadFile(corpus.ReadFileIn{Path: f.abs})
		var data any
		if err == nil {
			err = json.Unmarshal([]byte(corpus.DecodeReplace(out.Data)), &data)
		}
		if err != nil {
			return nil, fmt.Sprintf("%s could not be read as a catalogue (ValueError: %v)", f.rel, err)
		}
		obj, _ := data.(map[string]any)
		entries, isList := obj["mutations"].([]any)
		if !isList {
			return nil, fmt.Sprintf("%s could not be read as a catalogue (it is not a JSON object whose \"mutations\" is a list)", f.rel)
		}
		source, hasSource := "", false
		if f.rel != "tests/mutations.json" {
			source, hasSource = strings.TrimSuffix(strings.TrimPrefix(f.rel, "tests/mutations/"), ".json"), true
		}
		if hasSource && len(entries) == 0 {
			return nil, f.rel + " could not be read as a catalogue (it holds no entries, which the campaign refuses)"
		}
		for i, e := range entries {
			entry, _ := e.(map[string]any)
			label, isStr := entry["label"].(string)
			if entry == nil || !isStr {
				return nil, fmt.Sprintf("%s could not be read as a catalogue (its entry %d is not an object with a string \"label\")", f.rel, i)
			}
			if strict {
				for _, fld := range entryFields {
					v, present := entry[fld.name]
					if !fld.holds(v, present) {
						return nil, fmt.Sprintf("%s could not be read as a catalogue (its entry %d's \"%s\" is not what the campaign requires)", f.rel, i, fld.name)
					}
				}
			}
			if hasSource && entry["file"] != source {
				return nil, fmt.Sprintf("%s could not be read as a catalogue (its entry %d mutates %s, not '%s', which the campaign refuses)", f.rel, i, pyRepr(entry["file"]), source)
			}
			if strict {
				if prior, ok := seen[strings.ToLower(label)]; ok {
					return nil, fmt.Sprintf("%s could not be read as a catalogue (the label '%s' is used again, after %s, which the campaign refuses)", f.rel, label, prior)
				}
				seen[strings.ToLower(label)] = f.rel
			}
		}
		for _, e := range entries {
			labels[e.(map[string]any)["label"].(string)] = true
		}
	}
	return labels, ""
}

// lexists is os.path.lexists(root/rel): the name is in its directory's listing, whatever it points at.
func (w World) lexists(rel string) bool {
	abs := w.abs(rel)
	ls, err := w.Env.ListDir(corpus.ListDirIn{Path: path.Dir(abs)})
	if err != nil {
		return false
	}
	base := path.Base(abs)
	for _, e := range ls.Entries {
		if e.Name == base {
			return true
		}
	}
	return false
}

func pyRepr(v any) string {
	if s, ok := v.(string); ok {
		return "'" + s + "'"
	}
	if v == nil {
		return "None"
	}
	return fmt.Sprint(v)
}

// EnforcementIn is check_enforcement's input. GateDir is the directory the harness's own gates live in.
type EnforcementIn struct {
	World   World
	Lookup  TestLookup
	Name    string
	Text    string
	GateDir string
	Errors  *report.Findings
}

// EnforcementOut returns the collector.
type EnforcementOut struct{ Findings *report.Findings }

func (in EnforcementIn) isFile(p string) bool {
	st, err := in.World.Env.Stat(corpus.StatIn{Path: p})
	return err == nil && st.IsRegular
}

// resolveEnforcement is resolve_enforcement(pointer, root, tracked): the form, or "".
func resolveEnforcement(in EnforcementIn, pointer string) string {
	w := in.World
	if leavesTheTree(pointer) {
		return ""
	}
	if labels, _ := w.mutationLabels(); len(labels) > 0 && labels[pointer] {
		return "mutation"
	}
	if rel, name, ok := strings.Cut(pointer, "::"); ok {
		f, found := w.resolveTestFile(pyStrip(rel))
		if found && !f.IsDir {
			raw, readable := w.readTestSource(f)
			if !readable {
				return "unproven"
			}
			wanted := pyStrip(name)
			suffix := strings.ToLower(pySuffix(pathName(f.Abs)))
			javascript := jsSuffixes[suffix]
			status := ""
			if wanted != "" && (javascript || looksLikeATest(f)) {
				status = in.Lookup.Lookup(LookupIn{Kind: "enforce", Path: f.Rel, Name: wanted, Source: raw}).Status
			}
			if wanted != "" && !javascript && looksLikeATest(f) && status == "found" {
				return "test"
			}
			if wanted != "" && javascript && status != "missing" {
				if status == "found" {
					return "test"
				}
				return "unproven"
			}
		}
		return ""
	}
	if !strings.Contains(strings.ReplaceAll(pointer, "\\", "/"), "/") {
		for _, g := range []string{path.Join(w.Root, "bin", pointer), path.Join(in.GateDir, pointer)} {
			if in.isFile(g) {
				return "gate"
			}
		}
	}
	return ""
}

// CheckEnforcement is check_enforcement (adr-lint 4298): advise when a record names a check that does not exist.
func CheckEnforcement(in EnforcementIn) EnforcementOut {
	errs := collector(in.Errors)
	for _, pointer := range enforcementPointers(in.Text) {
		form := resolveEnforcement(in, pointer)
		if form == "unproven" {
			errs.Advise(fmt.Sprintf("%s: Enforced-by names `%s`, and whether that test exists is UNPROVEN: the lexer could not read its file as far as the name, past a `/` or a literal it cannot place — could-not-look, not a pointer to nothing. Rewrite that construct, or name the check another way", in.Name, pointer))
			continue
		}
		if form == "" {
			if _, unread := in.World.mutationLabels(); unread != "" {
				errs.Advise(fmt.Sprintf("%s: Enforced-by names `%s`, which is not a `path::name` test that exists or a gate in bin/, and whether it is a mutation label is UNPROVEN: %s. Make it one, or name the check another way", in.Name, pointer, unread))
				continue
			}
			errs.Advise(fmt.Sprintf("%s: Enforced-by names `%s`, which is not a mutation label in tests/mutations.json or tests/mutations/<source>.json, a `path::name` test that exists, or a gate in bin/ — a pointer to nothing is the rot this header exists to avoid. Name the check, or say `None — <reason>`", in.Name, pointer))
		}
	}
	return EnforcementOut{Findings: errs}
}

var _ = textx.IsSpace
