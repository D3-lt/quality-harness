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
	inspect  *inspection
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

// All evidence checks on a task share one fence-aware scan. The last occurrence
// of a repeated heading wins, as in grammar.SectionsOf.
type taskEvidence struct {
	acceptanceOut
	header      string
	lines, vlog []string
	present     bool
	unreadable  *string
}

func readEvidence(text string) taskEvidence {
	var e taskEvidence
	scan := grammar.Scan(grammar.ScanIn{Text: text})
	// Scan already found the first real heading. Only inspect the prefix for
	// status and decision metadata, even on tasks with very long logs.
	if strings.Contains(text, "Status") || strings.Contains(text, decisionMarker) {
		head := text
		if len(scan.Sections) > 0 {
			head = textx.Slice(text, 0, scan.Sections[0].Start)
		}
		e.header = strings.Join(grammar.HeaderLines(grammar.HeaderLinesIn{Text: head}).Lines, "\n")
	}
	for _, section := range scan.Sections {
		switch section.Heading {
		case "Acceptance":
			e.lines, e.present = section.Lines, true
		case "Verification Log":
			// All readers, including human STOP and unproven diagnostics, must
			// agree on which lines are evidence. Reuse this scan's own buffer.
			e.vlog = section.Lines[:0]
			for line := range checksio.VerificationRows(section.Lines) {
				e.vlog = append(e.vlog, line)
			}
		}
	}
	e.acceptanceOut = acceptance(e.lines)
	if scan.Open {
		e.unreadable = ptr(fmt.Sprintf("has a code fence opened at line %d (%s) that never closes, so its Acceptance and Verification Log could not be read; close the fence", scan.OpenLine, pyStrip(scan.OpenOpener)))
	}
	return e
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
	if !strings.Contains(text, name) {
		return ""
	}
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

const decisionMarker = "**Awaiting-decision:**"

// A task can quote another task in a step or a code fence. Only the task's
// own header can stop it. A blank choice must not consume the next header.
func decisionStop(header string) *string {
	if !strings.Contains(header, decisionMarker) {
		return nil
	}
	comment := false
	for line := range strings.SplitSeq(header, "\n") {
		visible := grammar.WithoutMarkdownComments(grammar.HTMLCommentIn{Line: line, Active: comment})
		comment = visible.Active
		if choice, ok := strings.CutPrefix(visible.Visible, decisionMarker); ok {
			value := pyStrip(choice)
			if value == "" {
				value = "missing choice"
			}
			return ptr("Awaiting-decision: " + value)
		}
	}
	return nil
}

// taskStatus is task_status: the task's own Status word, lowercased, from its header block; false for None.
func taskStatus(header string) (string, bool) {
	if header == "" {
		return "", false
	}
	m := statusLine.FindStringSubmatch(header)
	if m == nil {
		return "", false
	}
	return pyLower(pyStripChars(pyStrip(m[1]), "`*")), true
}

// statusWords is the whole status and its first word, as terminal_stop and status_stop read them.
func statusWords(header string) (status, first string, ok bool) {
	status, ok = taskStatus(header)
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

// A terminal status also overrides completion. An unknown status only stops
// a task without proof, so preserve both decisions from the same header.
func statusStops(header string) (terminal, stopped *string) {
	status, first, ok := statusWords(header)
	if ok && (in(terminalStatuses, status) || in(terminalStatuses, first)) {
		why := ptr(fmt.Sprintf("its own **Status:** says `%s` — %s", first, status))
		return why, why
	}
	if !ok || in(buildableStatuses, status) || in(buildableStatuses, first) {
		return nil, nil
	}
	return nil, ptr(fmt.Sprintf("its own **Status:** reads `%s`, which this router does not recognise — it is not offered as ready, because an unknown status is not evidence that the work is wanted", status))
}

// acceptanceOut is acceptance(text): the fence (or None), its first command line ("human-observed" or None without a
// fence), and its digest (None without a fence).
type acceptanceOut struct {
	fence, first, digest string
	hasFence, hasFirst   bool
}

func (a acceptanceOut) human() bool { return !a.hasFence && a.hasFirst && a.first == "human-observed" }

func acceptance(lines []string) acceptanceOut {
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

// Share the matching run with diagnostics and the optional step reader.
func (r *run) isDone(path, text string, a taskEvidence, root string) (bool, checksio.LatestAcceptanceOut) {
	if a.human() {
		current := checksio.SignoffDigest(checksio.SignoffDigestIn{Lines: a.lines, Present: a.present})
		for _, raw := range a.vlog {
			line := pyStrip(raw)
			if rows.RowDateProblem(rows.DateProblemIn{Line: line, Env: r.env}).Problem != "" {
				continue
			}
			note, ok := humanSignoff(line)
			if ok && checksio.SignoffBinding(checksio.SignoffBindingIn{Note: note, Current: current.Digest, HaveCurrent: current.OK}).Binding != "stale" {
				return true, checksio.LatestAcceptanceOut{}
			}
		}
	}
	if !a.hasFence || len(a.vlog) == 0 {
		return false, checksio.LatestAcceptanceOut{}
	}
	latest := checksio.LatestAcceptance(checksio.LatestAcceptanceIn{
		Log: a.vlog, Digest: a.digest, Command: a.fence, Env: r.env,
		ObjectFormat: func() string { return r.objectFormat(root) },
	})
	if latest.Exit != "0" {
		return false, latest
	}
	// The lock reader already recognizes historical logs. A legacy pass
	// appended after a modern red must not waive its lock.
	blocked := r.lockAnswer(lockBlocksDone, root, path, text, func(w checksio.World) []string {
		if checksio.LockBlocksDone(checksio.LockBlocksDoneIn{World: w, Lookup: checksio.GoTestLookup{World: w}, Text: text}).Blocks {
			return []string{"blocks"}
		}
		return []string{}
	})
	return len(blocked) == 0, latest
}

// unprovableEvidence is unprovable_evidence: why a NOT-done task nonetheless carries an exit-0 entry.
func (r *run) unprovableEvidence(path, text string, a taskEvidence, root string, latest checksio.LatestAcceptanceOut) (string, bool) {
	if latest.HadPass && latest.Exit != "0" {
		return fmt.Sprintf("passed earlier, but the latest run of this Acceptance returned exit %s. Inspect the failure and re-run `adr-verify`", latest.Exit), true
	}
	vlog := a.vlog
	if !a.hasFence && !a.human() && strings.Contains(strings.Join(vlog, "\n"), "· exit 0 ·") {
		return "this task carries exit-0 evidence but no runnable Acceptance fence was read — a `## Acceptance` heading needs a plain space after `##`, and the section a ```bash fence — so adr-verify has nothing to run until the task file says what to run", true
	}
	current, other, legacy := latest.Exit == "0", false, false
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

// humanStop is human_stop: the LAST sign-off note when it says STOP and no later exit-0 row for this fence clears it.
func (r *run) humanStop(a taskEvidence, root string) (string, bool) {
	last, lastNote := -1, ""
	for i := len(a.vlog) - 1; i >= 0; i-- {
		if note, ok := humanSignoff(pyStrip(a.vlog[i])); ok {
			last, lastNote = i, note
			break
		}
	}
	if last < 0 {
		return "", false
	}
	if a.hasFence {
		day := textx.Slice(pyStrip(a.vlog[last]), 2, 12)
		for _, raw := range a.vlog[last+1:] {
			row := pyStrip(raw)
			d := digestRow(row)
			if d.Matched && d.Groups["exit"] == "0" && d.Groups["digest"] == a.digest &&
				!checksio.RowIsLockSnapshot(row) && !strings.HasPrefix(d.Groups["command"], "adr-verify --relock") &&
				r.shaFits(row, root) && textx.Slice(row, 2, 12) >= day && !rows.RowDateProblem(rows.DateProblemIn{Line: row, Env: r.env}).Found {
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
