package task

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"adrlint/checks/io"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/report"
	"adrlint/textx"
)

const proofMapLegacy = "%s: UNRUN — the proof-map cross-check did not run here: no **Proof map:** header. Nothing has checked that every Ordered Step names its proof, or that the Tests table's Steps column reaches them. To run it, add `**Proof map:** v1` beside the other headers, give each step an `[S<n>]` id, and name those ids in the Tests table's Steps column"

var (
	orderedRe   = regexp.MustCompile(`^( {0,3})(\p{Nd}+)\.( +)(.*)$`)
	identityRe  = reMust(`^\[S([1-9]\p{Nd}*)\](?:[`, sp, `]+|$)`)
	humanProof  = regexp.MustCompile(`\[proof: human: ([^\]\r\n]*)\]`)
	separatorRe = regexp.MustCompile(`^:?-{3,}:?$`)
	stepsCellRe = reMust(`^S[1-9]\p{Nd}*(?:[`, sp, `]*,[`, sp, `]*S[1-9]\p{Nd}*)*$`)
	hashHeading = reMust(`^##[`, sp, `]+`)
)

func stepNumber(s string) int { return digitsInt(s[1:]) }

func digitsInt(s string) int {
	v := textx.Int(textx.IntIn{Digits: s}).Value
	if v == nil || !v.IsInt64() {
		return 1 << 60
	}
	return int(v.Int64())
}

// ProofStep preserves the document's order. IDs are identities, not ordinals.
// A non-test proof always needs separate review, even alongside named tests.
type ProofStep struct {
	ID     string             `json:"id"`
	Text   string             `json:"text"`
	Tests  []checksio.TestRef `json:"tests,omitempty"`
	Manual bool               `json:"manual,omitempty"`
}

type ProofMapIn struct{ Name, Text string }
type ProofMapOut struct {
	Goal, Invariants, Stop string
	Steps                  []ProofStep
	Problem                string
}

// ReadProofMap projects the same v1 links as the linter. A malformed or
// incomplete plan must never supply a runnable prefix.
func ReadProofMap(in ProofMapIn) ProofMapOut {
	if repeated := grammar.RepeatedHeadings(grammar.RepeatedHeadingsIn{Text: in.Text}).Headings; len(repeated) > 0 {
		return ProofMapOut{Problem: "duplicate section: " + repeated[0]}
	}
	if grammar.UnterminatedFence(grammar.UnterminatedFenceIn{Text: in.Text}).Open {
		return ProofMapOut{Problem: "unterminated fence"}
	}
	var plan ProofMapOut
	var errs report.Findings
	checkStepProofMap(in.Name, in.Text, &plan, &errs)
	if len(errs.Blocking) > 0 {
		return ProofMapOut{Problem: errs.Blocking[0]}
	}
	if len(plan.Steps) == 0 {
		return ProofMapOut{Problem: "step control requires **Proof map:** v1"}
	}
	return plan
}

// checkStepProofMap is check_step_proof_map (adr-lint 1435): identities and links only, never prose.
func checkStepProofMap(name, text string, plan *ProofMapOut, errs *report.Findings) {
	var metadata []string
	var fenced fenceState
	comment := false
	for _, line := range splitlines(text) {
		was := fenced.open()
		visible := line
		if !was {
			visible, comment = withoutHTMLComments(line, comment)
		}
		var fenceLine bool
		fenced, fenceLine = markdownFenceState(visible, fenced)
		if !was && !fenceLine && hashHeading.MatchString(visible) {
			break
		}
		if fenceLine {
			continue
		}
		if !fenced.open() {
			metadata = append(metadata, visible)
		}
	}
	var headers []string
	for _, line := range metadata {
		if strings.HasPrefix(line, "**Proof map:**") {
			headers = append(headers, line[len("**Proof map:**"):])
		}
	}
	if len(headers) == 0 {
		errs.Advise(fmt.Sprintf(proofMapLegacy, name))
		return
	}
	if len(headers) != 1 {
		errs.Append(fmt.Sprintf("%s: **Proof map:** appears %d times; a task selects exactly one proof-map version", name, len(headers)))
		return
	}
	version := pyStrip(headers[0])
	if version == "" {
		errs.Append(name + ": **Proof map:** is present but empty; expected v1")
		return
	}
	if version != "v1" {
		errs.Append(fmt.Sprintf("%s: **Proof map:** names unsupported version %s; the only supported version is v1", name, checksio.PyRepr(version)))
		return
	}

	proofSecs := proofMapSections(text)
	var position map[string]int
	if plan != nil {
		position = make(map[string]int)
		plan.Goal = pyStrip(strings.Join(proofSecs["Goal"], "\n"))
		plan.Invariants = pyStrip(strings.Join(proofSecs["Invariants"], "\n"))
		plan.Stop = pyStrip(strings.Join(proofSecs["Stop Condition"], "\n"))
	}
	ordered := proofSecs["Ordered Steps"]
	nestingAt := 0
	for _, line := range ordered {
		if m := orderedRe.FindStringSubmatch(line); m != nil {
			nestingAt = len(m[1]) + 3
			break
		}
	}
	type block struct{ ordinal, body, proof string }
	var blocks []*block
	var current *block
	contentIndent := 0
	var fenced2 fenceState
	for _, line := range ordered {
		relative := line
		if current != nil && strings.HasPrefix(line, strings.Repeat(" ", contentIndent)) {
			relative = line[contentIndent:]
		}
		was := fenced2.open()
		var fenceLine bool
		fenced2, fenceLine = markdownFenceState(relative, fenced2)
		if fenceLine || was || fenced2.open() {
			continue
		}
		m := orderedRe.FindStringSubmatch(line)
		if m != nil && len(m[1]) < nestingAt {
			current = &block{m[2], m[4], m[4]}
			blocks = append(blocks, current)
			contentIndent = len(m[1]) + runeLen(m[2]) + 1 + len(m[3])
		} else if current != nil && !indentedCodeRe.MatchString(relative) {
			current.proof += "\n" + line
		}
	}

	type stepRow struct {
		id     string
		inline bool
	}
	var stepRows []stepRow
	counts := map[string]int{}
	for _, b := range blocks {
		m := identityRe.FindStringSubmatch(b.body)
		if m == nil {
			errs.Append(fmt.Sprintf("%s: Ordered Steps step %s must begin immediately with a stable [S<n>] identity using a positive, non-zero-padded integer", name, b.ordinal))
			continue
		}
		id := "S" + m[1]
		counts[id]++
		inline := strings.Contains(b.proof, "[proof: acceptance]") || strings.Contains(b.proof, "[proof: mutation]")
		if !inline {
			for _, h := range humanProof.FindAllStringSubmatch(b.proof, -1) {
				if pyStrip(h[1]) != "" {
					inline = true
					break
				}
			}
		}
		stepRows = append(stepRows, stepRow{id, inline})
		if plan != nil {
			body := pyStrip(b.proof[len(m[0]):])
			if body == "" {
				errs.Append(name + ": no instruction for " + id)
			}
			position[id] = len(plan.Steps)
			plan.Steps = append(plan.Steps, ProofStep{ID: id, Text: body, Manual: inline})
		}
	}
	if len(stepRows) == 0 {
		errs.Append(name + ": Proof map: v1 has no valid top-level Ordered Steps")
	}
	var ids []string
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if counts[id] > 1 {
			errs.Append(fmt.Sprintf("%s: duplicate Ordered Steps identity %s; each stable ID must name exactly one step", name, id))
		}
	}

	table := testsTable(testsRows(proofSecs["Tests"], true))
	headerOK := false
	if len(table) == 0 {
		errs.Append(name + ": Tests table must put Steps in its fifth column")
	} else {
		header := table[0]
		headerOK = len(header) == 5 && header[4] == "Steps"
		if !headerOK {
			errs.Append(name + ": Tests table must have exactly five columns and put Steps fifth")
		}
	}
	allSeparators := func(cells []string) bool {
		for _, c := range cells {
			if !separatorRe.MatchString(c) {
				return false
			}
		}
		return true
	}
	if headerOK {
		var separator []string
		if len(table) > 1 {
			separator = table[1]
		}
		if len(separator) == 0 || !allSeparators(separator) {
			errs.Append(name + ": Tests table header must be followed immediately by a five-cell Markdown separator")
		} else if len(separator) != 5 {
			errs.Append(name + ": Tests table separator must have exactly five cells")
		}
	}

	covered := map[string]bool{}
	if headerOK {
		for i, cells := range table[1:] {
			rowNumber := i + 1
			if len(cells) > 0 && allSeparators(cells) {
				continue
			}
			if len(cells) != 5 {
				errs.Append(fmt.Sprintf("%s: Tests data row %d must have exactly five cells, with Steps fifth", name, rowNumber))
				continue
			}
			cell := cells[4]
			if cell == "—" {
				continue
			}
			if !stepsCellRe.MatchString(cell) {
				errs.Append(fmt.Sprintf("%s: invalid Steps cell %s; use — or a comma-separated list such as S1, S3", name, checksio.PyRepr(cell)))
				continue
			}
			var refs []string
			seen := map[string]bool{}
			dup := false
			for _, t := range strings.Split(cell, ",") {
				t = pyStrip(t)
				refs = append(refs, t)
				dup = dup || seen[t]
				seen[t] = true
			}
			if dup {
				errs.Append(fmt.Sprintf("%s: invalid Steps cell %s; repeated tokens do not name additional proof", name, checksio.PyRepr(cell)))
				continue
			}
			nm, file := firstBacktick.FindStringSubmatch(cells[0]), firstBacktick.FindStringSubmatch(cells[1])
			if nm == nil || file == nil {
				errs.Append(fmt.Sprintf("%s: Tests row %d cannot carry Steps references because its test name and file are not both backticked, so the task's Tests reader does not retain it", name, rowNumber))
				continue
			}
			if plan != nil && (pyStrip(nm[1]) == "" || pyStrip(file[1]) == "" || strings.HasPrefix(pyLower(cells[0]), "test name")) {
				errs.Append(fmt.Sprintf("%s: Tests row %d needs a test name and file retained by the lock reader", name, rowNumber))
				continue
			}
			for _, id := range refs {
				if counts[id] != 1 {
					errs.Append(fmt.Sprintf("%s: Tests Steps reference %s names no Ordered Step with a unique identity", name, id))
				} else {
					covered[id] = true
					if plan != nil {
						step := &plan.Steps[position[id]]
						step.Tests = append(step.Tests, checksio.TestRef{Name: pyStrip(nm[1]), Rel: strings.ReplaceAll(pyStrip(file[1]), "\\", "/")})
					}
				}
			}
		}
	}
	for _, s := range stepRows {
		if counts[s.id] == 1 && !covered[s.id] && !s.inline {
			errs.Append(fmt.Sprintf("%s: Ordered Step %s is not referenced by any Tests row and has no valid proof marker", name, s.id))
		}
	}
	if plan != nil {
		return
	}

	named := map[string]bool{}
	sawField := false
	for line := range checksio.VerificationRows(sectionMap(text)["Verification Log"]) {
		m := rows.MatchRow(rows.MatchIn{Kind: rows.VlogDigest, Line: pyStrip(line)})
		if !m.Matched || m.Groups["steps"] == "" {
			continue
		}
		sawField = true
		if m.Groups["exit"] == "0" && !checksio.RowIsLockSnapshot(line) {
			for _, t := range strings.Split(m.Groups["steps"], ",") {
				named[pyStrip(t)] = true
			}
		}
	}
	if sawField {
		byNumber := func(m map[string]bool) []string {
			var out []string
			for k := range m {
				out = append(out, k)
			}
			sort.Slice(out, func(i, j int) bool { return stepNumber(out[i]) < stepNumber(out[j]) })
			return out
		}
		namedList := byNumber(named)
		for _, id := range byNumber(covered) {
			if !named[id] {
				joined := strings.Join(namedList, ", ")
				if joined == "" {
					joined = "none"
				}
				errs.Advise(fmt.Sprintf("%s: Ordered Step %s is proved by a named test and no run names it — the runs that recorded steps named %s. Nothing has shown that step happened; record it with `adr-verify <task.md> --steps %s`.", name, id, joined, id))
			}
		}
	}
}
