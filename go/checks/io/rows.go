package checksio

// The log-row grammar and the "which tasks are done / evidenced / need a mutant" readers
// (adr-lint 283-430, 2529-2560, 2780-2820, 3379; record.py 1320-1352, 4098-4140). TODO grammar

import (
	"sort"
	"strings"

	"adrlint/grammar"
	"adrlint/textx"
)

const (
	dateRe     = `\p{Nd}{4}-\p{Nd}{2}-\p{Nd}{2}`
	shaField   = `(?:[0-9a-f]{4,64}\*?|no-git)`
	msField    = `(?: · ms:(?P<ms>\p{Nd}+))?`
	msAnon     = `(?: · ms:\p{Nd}+)?`
	stepsAnon  = `(?: · steps:S[1-9]\p{Nd}*(?:,S[1-9]\p{Nd}*)*)?`
	lockAnon   = `(?: · test-lock-sha256:[0-9a-f]{64})?(?: · test-lock-b64:[A-Za-z0-9_-]+)?(?: · test-lock-file:[^` + sp + `·]+)?(?: · test-lock-kind:(?:relock|replace))?`
	digestOpt  = `(?: · acceptance-sha256:[0-9a-f]{64})?`
	coversAnon = `(?: · covers:[^·\n]+)?`
)

func codeSpan(q string) string {
	return "(?:`[^`\\n]" + q + "`|``(?:[^`\\n]|`[^`\\n])" + q + "``|```(?:[^`\\n]|`[^`\\n]|``[^`\\n])" + q + "```)"
}

var (
	toolArm  = shaField + " · mutant (?:(?:killed · exit [1-9]\\p{Nd}*)|(?:survived · exit 0)|(?:inconclusive · exit \\p{Nd}+)) · `[^`]+` · .+?"
	humanArm = "human-observed · mutant killed · test exit [1-9]\\p{Nd}* · `[^`]+` · line [1-9]\\p{Nd}* · from " + codeSpan("+") + " · to " + codeSpan("*") + " · test `[^`]+` · .+?"

	vlogRe       = reMust(`^- `, dateRe, ` · (?:`, shaField, ` · exit \p{Nd}+ · `+"`[^`]+`"+`|human-observed · .+)`, digestOpt, msField, stepsAnon, lockAnon, `$`)
	vlogDigestRe = reMust(`^- `, dateRe, ` · `, shaField, ` · exit (?P<exit>\p{Nd}+) · `+"`(?P<command>[^`]+)`"+` · acceptance-sha256:(?P<digest>[0-9a-f]{64})`, msField, stepsAnon, lockAnon, `$`)
	vlogTimedRe  = reMust(`^- `, dateRe, ` · `, shaField, ` · exit (?P<exit>\p{Nd}+) · `+"`(?P<command>[^`]+)`"+`(?: · acceptance-sha256:(?P<digest>[0-9a-f]{64}))?`, msField, stepsAnon, lockAnon, `$`)
	vlogLegacyRe = reMust(`^- `, dateRe, ` · `, shaField, ` · exit (?P<exit>\p{Nd}+) · `+"`(?P<command>[^`]+)`"+`$`)
	mlogRe       = reMust(`^- `, dateRe, ` · (?:`, toolArm, `|`, humanArm, `)`, digestOpt, coversAnon, `$`)
	mlogDigestRe = reMust(`^- (?P<date>`, dateRe, `) · `, shaField, ` · mutant (?P<verdict>killed|survived|inconclusive) · exit (?P<exit>\p{Nd}+) · `+"`[^`]+`"+` · .+? · acceptance-sha256:(?P<digest>[0-9a-f]{64})(?: · covers:(?P<covers>[^·\n]+))?$`)
	machineRe    = reMust(`^- (?P<date>`, dateRe, `) · `, shaField, ` · exit (?P<exit>\p{Nd}+) · `+"`")
	rowLockSha   = reMust(` · test-lock-sha256:([0-9a-f]{64})(?: · test-lock-b64:[A-Za-z0-9_-]+)?(?: · test-lock-file:[^`, sp, `·]+)?(?: · test-lock-kind:(relock|replace))?[ \t]*$`)
	ownDoneRe    = reMust(`(?mi)^[`, hsp, `]*[-*]?[`, hsp, `]*\*{0,2}(?:Status|State):?\*{0,2}:?[`, hsp, `]*done`)
	laneRe       = reMust(`(?i)^[`, sp, `]*LANE:[`, sp, `]*(poc|hotfix)[`, sp, `]*$`)
	testNameRe   = reMust(`(_test\.|\.test\.|\.spec\.|^test_|^test-)`)
	signoffRe    = reMust(` · acceptance-sha256:([0-9a-f]{64})[`, sp, `]*$`)
	humanProofRe = reMust(`\[proof: human: ([^\]\r\n]*)\]`)
	stepIDRe     = reMust(`^(?:(\p{Nd}+)[.)]|[-*])[ \t]+(?:\[S([1-9]\p{Nd}*)\])?`)
	signedStepRe = reMust(`S[1-9]\p{Nd}*`)
	taskCellRe   = reMust(`(?i)^\[?(T\p{Nd}+)`)
)

// ---- which tasks ----

// doneTaskIDs is done_task_ids(readme_text): ids a README marks done, whatever column the status sits in.
func doneTaskIDs(readme string) []string {
	var out []string
	for _, line := range gfmTableLines(splitlines(readme)) {
		cells := gfmTableCells(line)
		if len(cells) < 2 {
			continue
		}
		index, tid := -1, ""
		for i, c := range cells {
			if m := taskCellRe.FindStringSubmatchIndex(c); m != nil && !wordAt(c, m[1]) {
				index, tid = i, strings.ToUpper(c[m[2]:m[3]])
				break
			}
		}
		if index < 0 {
			continue
		}
		for _, c := range cells[index+1:] {
			if strings.ToLower(c) == "done" {
				out = append(out, tid)
				break
			}
		}
	}
	return out
}

// taskLane is task_lane(text): poc or hotfix when the first line says so, else "".
func taskLane(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	if m := laneRe.FindStringSubmatch(first); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// TaskNeedsMutantIn is task_needs_mutant's input.
type TaskNeedsMutantIn struct{ Text string }

// TaskNeedsMutantOut says whether done asks the task for a `mutant killed` row.
type TaskNeedsMutantOut struct{ Needs bool }

// TaskNeedsMutant is task_needs_mutant (docs/port/semantics.md section 1): true unless the task has an Affected Files
// data row and every such path is a test path. No data row means unknown, and unknown requires the mutant.
func TaskNeedsMutant(in TaskNeedsMutantIn) TaskNeedsMutantOut {
	var paths []string
	for _, ln := range gfmTableLines(section(in.Text, "Affected Files")) {
		if spans := backtickSpans.FindAllStringSubmatch(ln, 1); len(spans) > 0 {
			paths = append(paths, spans[0][1])
		}
	}
	if len(paths) == 0 {
		return TaskNeedsMutantOut{Needs: true}
	}
	for _, p := range paths {
		parts := strings.Split(strings.ReplaceAll(p, "\\", "/"), "/")
		dirTest := false
		for _, x := range parts[:len(parts)-1] {
			switch strings.ToLower(x) {
			case "test", "tests", "__tests__", "spec", "specs":
				dirTest = true
			}
		}
		if !dirTest && !testNameRe.MatchString(strings.ToLower(parts[len(parts)-1])) {
			return TaskNeedsMutantOut{Needs: true}
		}
	}
	return TaskNeedsMutantOut{}
}

var backtickSpans = reMust("`([^`]+)`")

// TaskLaneIn / TaskLaneOut: task_lane as a boundary.
type TaskLaneIn struct{ Text string }
type TaskLaneOut struct{ Lane string }

// TaskLane is task_lane (docs/port/semantics.md section 2): "poc", "hotfix" or "" (a READY task).
func TaskLane(in TaskLaneIn) TaskLaneOut { return TaskLaneOut{Lane: taskLane(in.Text)} }

type taskSet struct {
	order []string
	byID  map[string]Task
}

func newTaskSet(tasks []Task) taskSet {
	s := taskSet{byID: map[string]Task{}}
	for _, t := range tasks {
		if _, ok := s.byID[t.ID]; !ok {
			s.order = append(s.order, t.ID)
		}
		s.byID[t.ID] = t
	}
	return s
}

func (s taskSet) get(id string) (Task, bool) { t, ok := s.byID[id]; return t, ok }

func (s taskSet) sortedIDs() []string {
	ids := append([]string(nil), s.order...)
	sort.Strings(ids)
	return ids
}

// ownDoneClaims is own_done_claims(infos): ids whose own header says done, sorted.
func ownDoneClaims(s taskSet) []string {
	var out []string
	for _, id := range s.sortedIDs() {
		head, _, _ := strings.Cut(s.byID[id].Text, "\n## ")
		for _, m := range ownDoneRe.FindAllStringIndex(head, -1) {
			if !wordAt(head, m[1]) {
				out = append(out, id)
				break
			}
		}
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// claimedDoneIDs is claimed_done_ids: the README's rows, then own claims, lane tasks left out.
func claimedDoneIDs(readme string, s taskSet) []string {
	var readmeDone []string
	if readme != "" {
		readmeDone = doneTaskIDs(readme)
	}
	done := append([]string(nil), readmeDone...)
	for _, t := range ownDoneClaims(s) {
		if !contains(readmeDone, t) {
			done = append(done, t)
		}
	}
	var out []string
	for _, t := range done {
		if taskLane(s.byID[t].Text) == "" {
			out = append(out, t)
		}
	}
	return out
}

// rowLockKind is _row_lock_sha(line): the match indices, or nil.
func rowLockMatch(line string) []int { return rowLockSha.FindStringSubmatchIndex(line) }

// vlogRowIsLockSnapshot is vlog_row_is_lock_snapshot.
func vlogRowIsLockSnapshot(line string) bool {
	m := rowLockMatch(pyStrip(line))
	return m != nil && m[4] >= 0
}

// evidencedTaskIDs is evidenced_task_ids: done, or carrying an exit-0 adr-verify row; lane tasks left out; sorted.
func evidencedTaskIDs(s taskSet, readme string) []string {
	ids := map[string]bool{}
	if readme != "" {
		for _, t := range doneTaskIDs(readme) {
			ids[t] = true
		}
	}
	for _, id := range s.order {
		inf := s.byID[id]
		if inf.Human {
			continue
		}
		for _, b := range inf.VLog {
			if vlogRe.MatchString(b) && strings.Contains(b, "· exit 0 ·") && !vlogRowIsLockSnapshot(b) {
				ids[id] = true
				break
			}
		}
	}
	var out []string
	for id := range ids {
		if taskLane(s.byID[id].Text) == "" {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// section helpers over a task's text.
func acceptanceDigest(cmd string) string {
	return grammar.AcceptanceDigest(grammar.AcceptanceDigestIn{Command: cmd}).Hex
}

var _ = textx.IsSpace
