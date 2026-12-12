package next

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/textx"
)

// The readers of one task file (adr-next 505-878): its Status, its Acceptance, whether its evidence makes it done, and
// why it is stopped or unproven.

// run is one query: the outside (Env), the two streams, and what one query asks once per git root. settle builds
// task dicts on several goroutines: worlds and formats are each read and written under their own lock.
type run struct {
	env      corpus.Env
	exe      string
	out      strings.Builder
	err      strings.Builder
	worldMu  sync.Mutex
	worlds   map[string]checksio.World
	formatMu sync.Mutex
	formats  map[string]string
	locks    lockIndex // the lock reader's answers kept in adr.index (lockindex.go)
	adopt    Adopter   // takes a kept lock answer's inputs (MainIn.Adopter); nil for none
	scan     *queryScan
}

// exitCode is sys.exit(code) inside a query: recovered where the query ends.
type exitCode struct{ code int }

func newRun(env corpus.Env, exe string) *run {
	return &run{env: env, exe: exe, worlds: map[string]checksio.World{}, formats: map[string]string{}}
}

func (r *run) exit(code int)             { panic(exitCode{code}) }
func (r *run) print(s string)            { r.out.WriteString(s + "\n") }
func (r *run) eprint(s string)           { r.err.WriteString(s + "\n") }
func (r *run) homeShown(p string) string { return homeShown(r.env, p) }

// world is the checks' World for a git root ("" for None), built once per query.
func (r *run) world(root string) checksio.World {
	if root == "" {
		return checksio.World{Env: r.env}
	}
	r.worldMu.Lock()
	defer r.worldMu.Unlock()
	if w, ok := r.worlds[root]; ok {
		return w
	}
	env := r.env
	if r.scan != nil {
		env = r.scan.lockEnv
	}
	w := checksio.World{Env: env, Corpus: corpus.New(corpus.NewIn{Env: env, Root: root}), Root: filepath.ToSlash(root), Run: checksio.NewRun()}
	r.worlds[root] = w
	return w
}

// objectFormat is object_format(root), asked once per root (the lock is held while it is asked, so once it is).
func (r *run) objectFormat(root string) string {
	r.formatMu.Lock()
	defer r.formatMu.Unlock()
	if f, ok := r.formats[root]; ok {
		return f
	}
	f := r.world(root).ObjectFormat()
	r.formats[root] = f
	return f
}

func (r *run) shaFits(row, root string) bool {
	sha := rows.RowSha(rows.RowShaIn{Row: row})
	// SHA-1 is the narrowest accepted format. Only an overlong field
	// needs the repository's format, never an empty verification log.
	in := rows.ShaFitsIn{Sha: sha.Sha, HasSha: sha.Found, Format: "sha1"}
	if rows.ShaFits(in).Fits {
		return true
	}
	in.Format = r.objectFormat(root)
	return rows.ShaFits(in).Fits
}

// section is sections_of(text).get(name): its lines, and whether it is there.
func section(text, name string) ([]string, bool) {
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		if s.Heading == name {
			return s.Lines, true
		}
	}
	return nil, false
}

// logRows is "\n".join(lines).split("\n"): no lines is one empty line.
func logRows(lines []string) []string {
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// headerVal is header_val: the stripped value, "" for None.
func headerVal(text, name string) string {
	return grammar.HeaderVal(grammar.HeaderValIn{Text: text, Name: name}).Value
}

var (
	terminalStatuses  = []string{"withdrawn", "superseded", "abandoned", "cancelled", "canceled"}
	buildableStatuses = []string{"pending", "partial", "todo", "ready", "in progress", "in-progress", "blocked", "done", "complete", "completed"}
)

func in(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// taskStatus is task_status: the task's own Status word, lowercased, from its header block; false for None.
func taskStatus(text string) (string, bool) {
	m := statusLine.FindStringSubmatch(strings.Join(grammar.HeaderLines(grammar.HeaderLinesIn{Text: text}).Lines, "\n"))
	if m == nil {
		return "", false
	}
	return pyLower(pyStripChars(pyStrip(m[1]), "`*")), true
}

// statusWords is the whole status and its first word, as terminal_stop and status_stop read them.
func statusWords(text string) (status, first string, ok bool) {
	status, ok = taskStatus(text)
	if !ok {
		return "", "", false
	}
	if words := pySplit(status); len(words) > 0 {
		first = pyStripChars(pyStripChars(words[0], ".,;:"), "`*")
	}
	return status, first, true
}

func conflictStop(lines []int) (string, bool) {
	if len(lines) == 0 {
		return "", false
	}
	nums := make([]string, len(lines))
	for i, n := range lines {
		nums[i] = fmt.Sprint(n)
	}
	return fmt.Sprintf("it holds unresolved merge-conflict markers (lines %s), so it is both sides of a merge at once and neither is read as evidence; resolve the merge first", strings.Join(nums, ", ")), true
}

func acceptanceStop(text string) (string, bool) {
	if acceptanceRE.MatchString(text) {
		return "", false
	}
	return "it has no `## Acceptance` section, so nothing can prove it done and it is not offered as ready; adr-lint names what a task file needs", true
}

// terminalStop is terminal_stop: why the task's own Status says it will never be built.
func terminalStop(text string) (string, bool) {
	status, first, ok := statusWords(text)
	if ok && (in(terminalStatuses, status) || in(terminalStatuses, first)) {
		return fmt.Sprintf("its own **Status:** says `%s` — %s", first, status), true
	}
	return "", false
}

// statusStop is status_stop: a terminal status, or one this router does not recognise.
func statusStop(text string) (string, bool) {
	if t, ok := terminalStop(text); ok {
		return t, true
	}
	status, first, ok := statusWords(text)
	if !ok || in(buildableStatuses, status) || in(buildableStatuses, first) {
		return "", false
	}
	return fmt.Sprintf("its own **Status:** reads `%s`, which this router does not recognise — it is not offered as ready, because an unknown status is not evidence that the work is wanted", status), true
}

// acceptanceOut is acceptance(text): the fence (or None), its first command line ("human-observed" or None without a
// fence), and its digest (None without a fence).
type acceptanceOut struct {
	fence, first, digest string
	hasFence, hasFirst   bool
}

func (a acceptanceOut) human() bool { return a.hasFirst && a.first == "human-observed" }

func acceptance(text string) acceptanceOut {
	lines, _ := section(text, "Acceptance")
	body := strings.Join(lines, "\n")
	raw := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Text: body})
	if !raw.Found {
		human := strings.Contains(body, "Acceptance is human-observed:")
		return acceptanceOut{first: "human-observed", hasFirst: human}
	}
	fence := grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: raw.Body}).Text
	var kept []string
	for _, ln := range strings.Split(fence, "\n") {
		if s := pyStrip(ln); s != "" {
			kept = append(kept, s)
		}
	}
	first := ""
	if len(kept) > 0 {
		first = kept[0]
	}
	for _, ln := range kept {
		if !preambleRE.MatchString(ln) {
			first = ln
			break
		}
	}
	digest := grammar.AcceptanceDigest(grammar.AcceptanceDigestIn{Command: fence}).Hex
	return acceptanceOut{fence: fence, first: first, digest: digest, hasFence: true, hasFirst: true}
}

// humanSignoff is VLOG_HUMAN_RE.match(line) not written by --human-mutant: its note, and whether it is one.
func humanSignoff(line string) (string, bool) {
	m := VlogHuman.MatchAt(SearchIn{Text: line})
	if !m.Found || HumanMutantNote.MatchAt(SearchIn{Text: m.Group(1)}).Found {
		return "", false
	}
	return m.Group(1), true
}

func digestRow(line string) rows.MatchOut {
	return rows.MatchRow(rows.MatchIn{Kind: rows.VlogDigest, Line: line})
}

// isDone is is_done: tool-written evidence only.
func (r *run) isDone(path, text string, a acceptanceOut, root string) bool {
	vlog, _ := section(text, "Verification Log")
	wantLegacy, haveLegacy := "", false
	if a.hasFence && a.hasFirst && !strings.Contains(a.fence, "\n") {
		wantLegacy, haveLegacy = strings.ReplaceAll(a.first, "`", "'"), true
	}
	human := a.human()
	var current checksio.SignoffDigestOut
	if human {
		acc, present := section(text, "Acceptance")
		current = checksio.SignoffDigest(checksio.SignoffDigestIn{Lines: acc, Present: present})
	}
	for _, line := range logRows(vlog) {
		line = pyStrip(line)
		if rows.RowDateProblem(rows.DateProblemIn{Line: line, Env: r.env}).Problem != "" {
			continue
		}
		if human {
			if note, ok := humanSignoff(line); ok {
				if checksio.SignoffBinding(checksio.SignoffBindingIn{Note: note, Current: current.Digest, HaveCurrent: current.OK}).Binding != "stale" {
					return true
				}
				continue
			}
		}
		if m := digestRow(line); m.Matched && m.Groups["exit"] == "0" && a.hasFence && a.digest != "" && m.Groups["digest"] == a.digest && r.shaFits(line, root) {
			if checksio.RowIsLockSnapshot(line) {
				continue
			}
			blocked := r.lockAnswer(lockBlocksDone, root, path, text, func(w checksio.World) []string {
				if checksio.LockBlocksDone(checksio.LockBlocksDoneIn{World: w, Lookup: checksio.GoTestLookup{World: w}, Text: text}).Blocks {
					return []string{"blocks"}
				}
				return []string{}
			})
			if len(blocked) > 0 {
				return false
			}
			return true
		}
		if haveLegacy {
			m := rows.MatchRow(rows.MatchIn{Kind: rows.VlogLegacy, Line: line})
			if m.Matched && m.Groups["exit"] == "0" && r.shaFits(line, root) &&
				!strings.HasSuffix(textx.Strip(textx.StripIn{Text: m.Groups["command"], Side: textx.Right}).Text, " …") && pyStrip(m.Groups["command"]) == wantLegacy {
				return true
			}
		}
	}
	return false
}

// unprovableEvidence is unprovable_evidence: why a NOT-done task nonetheless carries an exit-0 entry.
func (r *run) unprovableEvidence(path, text string, a acceptanceOut, root string) (string, bool) {
	vlog, _ := section(text, "Verification Log")
	if !a.hasFence && !a.human() && strings.Contains(strings.Join(vlog, "\n"), "· exit 0 ·") {
		return "this task carries exit-0 evidence but no runnable Acceptance fence was read — a `## Acceptance` heading needs a plain space after `##`, and the section a ```bash fence — so adr-verify has nothing to run until the task file says what to run", true
	}
	current, other, legacy := false, false, false
	for _, line := range logRows(vlog) {
		line = pyStrip(line)
		if !r.shaFits(line, root) {
			continue
		}
		if m := digestRow(line); m.Matched && m.Groups["exit"] == "0" {
			if checksio.RowIsLockSnapshot(line) {
				continue
			}
			if a.hasFence && a.digest != "" && m.Groups["digest"] == a.digest {
				current = true
			} else {
				other = true
			}
			continue
		}
		if m := rows.MatchRow(rows.MatchIn{Kind: rows.VlogLegacy, Line: line}); m.Matched && m.Groups["exit"] == "0" {
			legacy = true
		}
	}
	switch {
	case current:
		blocks := r.lockAnswer(lockFindings, root, path, text, func(w checksio.World) []string {
			return checksio.LockFindings(checksio.LockFindingsIn{World: w, Lookup: checksio.GoTestLookup{World: w}, VLog: vlog,
				Tests: checksio.TestsTableRows(checksio.TestsTableRowsIn{Text: text}).Rows, NoAdvice: true}).Blocks
		})
		if len(blocks) > 0 {
			return fmt.Sprintf("carries exit-0 evidence for this Acceptance, but its test lock withholds done — %s; `adr-lint` names the remedy", blocks[0]), true
		}
		return "", false
	case other:
		return "carries exit-0 evidence recorded against a different Acceptance — the fence changed after that run; re-run `adr-verify`", true
	case legacy:
		return "carries exit-0 evidence that predates acceptance digests and cannot prove this fence; re-run `adr-verify`", true
	}
	return "", false
}

// unreadableNote is unreadable_note: a code fence that never closes.
func unreadableNote(text string) (string, bool) {
	u := grammar.UnterminatedFence(grammar.UnterminatedFenceIn{Text: text})
	if !u.Open {
		return "", false
	}
	return fmt.Sprintf("has a code fence opened at line %d (%s) that never closes, so its Acceptance and Verification Log could not be read; close the fence", u.Line, pyStrip(u.Opener)), true
}

// humanStop is human_stop: the LAST sign-off note when it says STOP and no later exit-0 row for this fence clears it.
func (r *run) humanStop(text, root string) (string, bool) {
	vlog, _ := section(text, "Verification Log")
	all := logRows(vlog)
	stripped := make([]string, len(all))
	last, lastNote := -1, ""
	for i, row := range all {
		stripped[i] = pyStrip(row)
		if note, ok := humanSignoff(stripped[i]); ok {
			last, lastNote = i, note
		}
	}
	if last < 0 {
		return "", false
	}
	a := acceptance(text)
	if a.hasFence {
		day := textx.Slice(stripped[last], 2, 12)
		for _, row := range stripped[last+1:] {
			d := digestRow(row)
			if d.Matched && d.Groups["exit"] == "0" && d.Groups["digest"] == a.digest &&
				!strings.HasPrefix(d.Groups["command"], "adr-verify --relock") && r.shaFits(row, root) && textx.Slice(row, 2, 12) >= day {
				return "", false
			}
		}
	}
	note := checksio.SignoffBinding(checksio.SignoffBindingIn{Note: lastNote}).Note
	if humanOutcome(note) != "stop" {
		return "", false
	}
	if words, ok := stopWords(note); ok && words != "" {
		return fmt.Sprintf("a human sign-off says stop on «%s»: %s", words, note), true
	}
	return "a human sign-off says stop: " + note, true
}
