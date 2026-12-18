package checksio

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/report"
	"adrlint/textx"
)

const (
	durationRequiredFrom = "2026-09-02"
	mutationRequiredFrom = "2026-08-22"
)

// ---- what git and the state directory say (committed_lines, head_absent, head_rows, receipt_digests) ----

// committedLines is committed_lines(path): the lines HEAD holds, or ok=false for "could not look".
func (w World) committedLines(rel string) (map[string]bool, bool) {
	out := w.Corpus.ShowHead(corpus.ShowHeadIn{Path: rel})
	if !out.OK {
		return nil, false
	}
	set := map[string]bool{}
	for _, l := range splitlines(out.Text) {
		set[l] = true
	}
	return set, true
}

// headAbsent is head_absent(path): git answers that HEAD holds no file there. False wherever git did not answer.
func (w World) headAbsent(rel string) bool {
	out, ok := w.git("ls-tree", "--name-only", "HEAD", "--", rel)
	return ok && out.Code == 0 && pyStrip(out.Stdout) == ""
}

// headRows is head_rows(path, rows): the rows HEAD holds as a whole line of a tracked Markdown file, or ok=false.
func (w World) headRows(rows []string) (map[string]bool, bool) {
	if w.Root == "" {
		return nil, false
	}
	args := []string{"grep", "--no-color", "-h", "-I", "-F"}
	for _, r := range rows {
		args = append(args, "-e", pyStrip(r))
	}
	args = append(args, "HEAD", "--", "*.md")
	out, err := w.Env.Git(corpus.GitIn{Dir: w.Root, Args: args, Timeout: 30e9})
	if err != nil || (out.Code != 0 && out.Code != 1) {
		return nil, false
	}
	lines := map[string]bool{}
	for _, l := range splitlines(out.Stdout) {
		lines[pyStrip(l)] = true
	}
	held := map[string]bool{}
	for _, r := range rows {
		if lines[pyStrip(r)] {
			held[r] = true
		}
	}
	return held, true
}

// ReceiptDir binds ADR-117 receipts to the resolved worktree Git directory.
// The hooks and existing receipts hash the native path, including its Windows
// separators. Convert to the corpus's slash paths only after computing the key.
func ReceiptDir(gitDir, stateRoot string) string {
	own := filepath.Join(gitDir, "quality-harness")
	if stateRoot == "" {
		return own
	}
	return filepath.Join(stateRoot, sha256Hex(own)[:16])
}

// receiptDigests is receipt_digests(task): the row digests the receipts name, or ok=false for "could not look".
func (w World) receiptDigests(rel string) (map[string]bool, bool) {
	dir := path.Dir(w.abs(rel))
	out, err := w.Env.Git(corpus.GitIn{Dir: dir, Args: []string{"rev-parse", "--absolute-git-dir", "--show-prefix"}})
	if err != nil || out.Code != 0 {
		return nil, false
	}
	lines := strings.Split(out.Stdout, "\n")
	if len(lines) < 2 || pyStrip(lines[0]) == "" {
		return nil, false
	}
	gitDir, err := w.Env.Resolve(corpus.ResolveIn{Path: pyStrip(lines[0])})
	if err != nil {
		return nil, false
	}
	own := ReceiptDir(gitDir.Path, "")
	dirs := []string{own}
	if root := w.Env.Getenv(corpus.GetenvIn{Name: "QUALITY_HARNESS_STATE_DIR"}); root.Set && root.Value != "" {
		abs := root.Value
		if !filepath.IsAbs(abs) {
			if r, err := w.Env.Resolve(corpus.ResolveIn{Path: abs}); err == nil {
				abs = r.Path
			}
		}
		dirs = []string{ReceiptDir(gitDir.Path, abs), own}
	}
	found := map[string]bool{}
	for _, d := range dirs {
		data, err := w.Env.ReadFile(corpus.ReadFileIn{Path: filepath.ToSlash(filepath.Join(d, "receipts.jsonl"))})
		if err != nil {
			if isNotExist(err) {
				continue
			}
			return nil, false
		}
		for _, line := range strings.Split(corpus.DecodeReplace(data.Data), "\n") {
			var receipt map[string]json.RawMessage
			if json.Unmarshal([]byte(line), &receipt) != nil {
				continue
			}
			var sha string
			if json.Unmarshal(receipt["sha256"], &sha) == nil && receipt["sha256"] != nil {
				found[sha] = true
			}
		}
	}
	return found, true
}

func receiptDigest(row string) string { return sha256Hex(pyStrip(row)) }

// ---- check_receipts ----

// ReceiptsIn is check_receipts' input.
type ReceiptsIn struct {
	World  World
	Tasks  []Task
	Errors *report.Findings
}

// ReceiptsOut returns the collector the findings went into.
type ReceiptsOut struct{ Findings *report.Findings }

// CheckReceipts is check_receipts (adr-lint 2825, ADR-117 T2): a log row the committed file does not hold is
// refused unless an adr-verify receipt names it. Could-not-look accuses nothing (ADR-005).
func CheckReceipts(in ReceiptsIn) ReceiptsOut {
	errs := collector(in.Errors)
	tasks := newTaskSet(in.Tasks)
	for _, tid := range tasks.sortedIDs() {
		inf := tasks.byID[tid]
		if inf.Path == "" {
			continue
		}
		var rows []string
		for _, b := range inf.VLog {
			if vlogRe.MatchString(b) {
				rows = append(rows, b)
			}
		}
		for _, b := range inf.MLog {
			if mlogRe.MatchString(b) && !contains(rows, b) {
				rows = append(rows, b)
			}
		}
		if len(rows) == 0 {
			continue
		}
		known, judged := in.World.committedLines(inf.Path)
		if !judged {
			if !in.World.headAbsent(inf.Path) {
				continue
			}
			known = map[string]bool{}
		}
		held := map[string]bool{}
		for l := range known {
			held[pyStrip(l)] = true
		}
		var fresh []string
		for _, row := range rows {
			stamped := vlogTimedRe.FindStringSubmatch(row)
			if !held[pyStrip(row)] && !(judged && stamped != nil && stamped[vlogTimedRe.SubexpIndex("digest")] == "") {
				fresh = append(fresh, row)
			}
		}
		if len(fresh) > 0 && !judged {
			kept, ok := in.World.headRows(fresh)
			if !ok {
				continue
			}
			var rest []string
			for _, r := range fresh {
				if !kept[r] {
					rest = append(rest, r)
				}
			}
			fresh = rest
		}
		var names map[string]bool
		haveNames := false
		if len(fresh) > 0 {
			names, haveNames = in.World.receiptDigests(inf.Path)
		}
		older := false
		if haveNames {
			older = true
			for _, row := range rows {
				if names[receiptDigest(row)] {
					older = false
					break
				}
			}
		}
		if !haveNames {
			continue
		}
		for _, row := range fresh {
			if names[receiptDigest(row)] {
				continue
			}
			msg := fmt.Sprintf("%s: %s has a log row that is not in the committed file, and no adr-verify receipt names it — `%s`. adr-verify leaves a receipt in the repository's state directory for every row it writes; a row typed by hand is not evidence. Re-run `adr-verify <task.md>` (ADR-117)",
				inf.fileName(), tid, clipped(pyStrip(row), 120))
			if older {
				msg += ". No receipt names any row of this task, so its writer may predate receipts (3.8.48): an adr-verify reached through a forwarder runs the newest installed plugin, not this checkout's, and updating the installed plugin is the remedy"
			}
			errs.Append(msg)
		}
	}
	return ReceiptsOut{Findings: errs}
}

// ---- check_verification ----

// VerificationIn is check_verification's input.
type VerificationIn struct {
	World  World
	Tasks  []Task
	Readme string
	Errors *report.Findings
}

// VerificationOut returns the collector.
type VerificationOut struct{ Findings *report.Findings }

// implausiblyFast is implausibly_fast(ms, command): a floor, never an equality check.
func implausiblyFast(ms string, command string) bool {
	v := digitsValue(ms)
	for _, f := range floorMs {
		if v < f.ms && f.re.MatchString(command) {
			return true
		}
	}
	return false
}

var floorMs = []struct {
	re *regexp.Regexp
	ms int
}{
	{reMust(`\bdocker[`, sp, `]+(?:run|build|compose)\b`), 500},
	{reMust(`\b(?:go|cargo)[`, sp, `]+(?:build|vet|test)\b`), 200},
	{reMust(`\b(?:npm|pnpm|yarn)[`, sp, `]+(?:ci|install)\b`), 500},
	{reMust(`\bgit[`, sp, `]+clone\b`), 200},
}

// UnsignedStepsIn is a task's text.
type UnsignedStepsIn struct{ Text string }

// UnsignedStepsOut is the steps that carry a [proof: human: …] marker and no human-observed sign-off.
type UnsignedStepsOut struct{ Steps []string }

// UnsignedHumanProofSteps is unsigned_human_proof_steps(text) (record.py 1260, ADR-074 T4).
func UnsignedHumanProofSteps(in UnsignedStepsIn) UnsignedStepsOut {
	// Most tasks have no human proof marker. A marker cannot cross a line,
	// so those tasks can skip both section scans.
	if !humanProofRe.MatchString(in.Text) {
		return UnsignedStepsOut{}
	}
	text := in.Text
	signed := map[string]bool{}
	for line := range VerificationRows(section(text, "Verification Log")) {
		if strings.Contains(line, "· human-observed ·") {
			named := signedStepWord(line)
			if len(named) == 0 {
				return UnsignedStepsOut{}
			}
			for _, n := range named {
				signed[n] = true
			}
		}
	}
	var steps []string
	current := ""
	for _, line := range section(text, "Ordered Steps") {
		if m := stepIDRe.FindStringSubmatch(line); m != nil {
			if m[2] != "" {
				current = "S" + m[2]
			} else if m[1] != "" {
				current = "step " + m[1]
			}
		}
		if current == "" || contains(steps, current) || signed[current] {
			continue
		}
		for _, p := range humanProofRe.FindAllStringSubmatch(line, -1) {
			if pyStrip(p[1]) != "" {
				steps = append(steps, current)
				break
			}
		}
	}
	return UnsignedStepsOut{Steps: steps}
}

// signedStepWord is re.findall(r"\bS[1-9]\d*\b", line) with Unicode word boundaries.
func signedStepWord(line string) []string {
	var out []string
	for _, loc := range signedStepRe.FindAllStringIndex(line, -1) {
		before := false
		if loc[0] > 0 {
			r := []rune(line[:loc[0]])
			before = textx.IsWord(r[len(r)-1])
		}
		if !before && !wordAt(line, loc[1]) {
			out = append(out, line[loc[0]:loc[1]])
		}
	}
	return out
}

// SignoffDigestIn is the Acceptance section's lines, and whether the section is there.
type SignoffDigestIn struct {
	Lines   []string
	Present bool
}

// SignoffDigestOut is the digest; OK=false for no section.
type SignoffDigestOut struct {
	Digest string
	OK     bool
}

// SignoffDigest is signoff_digest(section): the digest of the runnable fence, else of the whole section.
func SignoffDigest(in SignoffDigestIn) SignoffDigestOut {
	lines, present := in.Lines, in.Present
	if !present {
		return SignoffDigestOut{}
	}
	cp := append([]string{}, lines...)
	fence := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Lines: cp})
	raw := strings.Join(cp, "\n")
	if fence.Found {
		raw = fence.Body
	}
	return SignoffDigestOut{Digest: acceptanceDigest(grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: raw}).Text), OK: true}
}

// SignoffBindingIn is a sign-off note and the Acceptance digest now (HaveCurrent=false for no section).
type SignoffBindingIn struct {
	Note, Current string
	HaveCurrent   bool
}

// SignoffBindingOut is bound, stale or legacy, and the note without its digest (signoff_binding's second half).
type SignoffBindingOut struct {
	Binding string
	Note    string
}

// SignoffBinding is signoff_binding(note, current): bound, stale or legacy.
func SignoffBinding(in SignoffBindingIn) SignoffBindingOut {
	m := signoffRe.FindStringSubmatchIndex(in.Note)
	if m == nil {
		return SignoffBindingOut{Binding: "legacy", Note: in.Note}
	}
	note := in.Note[:m[0]]
	if in.HaveCurrent && in.Note[m[2]:m[3]] == in.Current {
		return SignoffBindingOut{Binding: "bound", Note: note}
	}
	return SignoffBindingOut{Binding: "stale", Note: note}
}

// CheckVerification is check_verification (adr-lint 2873): a done claim requires tool-written passing evidence.
func CheckVerification(in VerificationIn) VerificationOut {
	errs := collector(in.Errors)
	tasks := newTaskSet(in.Tasks)
	var readmeDone []string
	if in.Readme != "" {
		readmeDone = doneTaskIDs(in.Readme)
	}
	claims := append([]string(nil), readmeDone...)
	for _, t := range ownDoneClaims(tasks) {
		if !contains(readmeDone, t) {
			claims = append(claims, t)
		}
	}
	for _, tid := range claims {
		inf, ok := tasks.get(tid)
		if !ok {
			continue
		}
		name := inf.fileName()
		if lane := taskLane(inf.Text); lane != "" {
			errs.Append(fmt.Sprintf("%s: %s is in lane %s and is marked done; a PoC ends \"waits main\", only the READY lane reaches done", name, tid, lane))
			continue
		}
		where := name
		if contains(readmeDone, tid) {
			where = "README.md"
		}
		var unsigned []string
		if !inf.Human {
			unsigned = UnsignedHumanProofSteps(UnsignedStepsIn{Text: inf.Text}).Steps
		}
		if len(unsigned) > 0 {
			verb := "name"
			if len(unsigned) == 1 {
				verb = "names"
			}
			errs.Advise(fmt.Sprintf("%s: %s is done, and %s %s [proof: human: …] with no '· human-observed ·' sign-off in its Verification Log; record what a human observed with `adr-verify %s --human \"…\"`. This is advice: done is unchanged",
				name, tid, strings.Join(unsigned, ", "), verb, name))
		}
		var known map[string]bool
		haveKnown := false
		if inf.Path != "" {
			known, haveKnown = in.World.committedLines(inf.Path)
		}
		if inf.Human {
			var signs []string
			for b := range VerificationRows(inf.VLog) {
				if strings.Contains(b, "· human-observed ·") && !strings.Contains(b, "· human-observed · mutant ") {
					signs = append(signs, pyStrip(b))
				}
			}
			acc, accOK := sectionOK(inf.Text, "Acceptance")
			dg := SignoffDigest(SignoffDigestIn{Lines: acc, Present: accOK})
			current, haveCurrent := dg.Digest, dg.OK
			recorded := map[string]bool{}
			for k := range known {
				recorded[pyStrip(k)] = true
			}
			type standing struct{ b, s string }
			var sts []standing
			for _, b := range signs {
				sts = append(sts, standing{b, SignoffBinding(SignoffBindingIn{Note: b, Current: current, HaveCurrent: haveCurrent}).Binding})
			}
			var fresh []string
			for _, st := range sts {
				if st.s == "legacy" && haveKnown && !recorded[st.b] {
					fresh = append(fresh, st.b)
				}
			}
			for range fresh {
				errs.Append(fmt.Sprintf("%s: %s has a human-observed sign-off carrying no acceptance-sha256 that is not in the committed file — a sign-off with no digest is legacy evidence, and legacy means already recorded. Re-sign with `adr-verify %s --human \"…\"`, which writes the digest itself", where, tid, name))
			}
			anyStale, anyGood := false, false
			for _, st := range sts {
				anyStale = anyStale || st.s == "stale"
				anyGood = anyGood || st.s == "bound" || (st.s == "legacy" && !contains(fresh, st.b))
			}
			if len(signs) == 0 {
				errs.Append(fmt.Sprintf("%s: %s marked done but its Verification Log has no '· human-observed ·' sign-off entry (adr-verify --human)", where, tid))
			} else if !anyGood && anyStale {
				errs.Append(fmt.Sprintf("%s: %s marked done but its human-observed sign-off was taken on another Acceptance — the Acceptance changed after it was signed, so the sign-off proves nothing about this one. Re-sign with `adr-verify %s --human \"…\"`", where, tid, name))
			}
			continue
		}
		if haveKnown {
			here := map[string]bool{}
			for _, l := range strings.Split(inf.Text, "\n") {
				here[pyStrip(l)] = true
			}
			gone := map[string]bool{}
			for b := range known {
				if vlogRe.MatchString(b) && !here[pyStrip(b)] {
					gone[b] = true
				}
			}
			var goneList []string
			for b := range gone {
				goneList = append(goneList, b)
			}
			sort.Strings(goneList)
			for _, g := range goneList {
				errs.Advise(fmt.Sprintf("%s: %s had an acceptance entry that the committed file still holds and this file no longer has — `%s` is no longer in this file. A row is evidence of a run that happened; removing one changes what the log claims about the work. If the fence changed, re-run `adr-verify <task.md>` on a clean tree rather than editing the log", name, tid, pyStrip(g)))
			}
		}
		want := ""
		if inf.AccAll != "" {
			want = acceptanceDigest(inf.AccAll)
		}
		var passing, failed, anyDigest, namedCurrent bool
		var first string
		for raw := range VerificationRows(inf.VLog) {
			row := strings.TrimRight(raw, " \t")
			if first == "" && vlogRe.MatchString(row) {
				first = row
			}
			timed := vlogTimedRe.FindStringSubmatch(row)
			if timed != nil {
				ms := timed[vlogTimedRe.SubexpIndex("ms")]
				exit := timed[vlogTimedRe.SubexpIndex("exit")]
				digest := timed[vlogTimedRe.SubexpIndex("digest")]
				pass := exit == "0" && !vlogRowIsLockSnapshot(row)
				failed = failed || exit != "0"
				passing = passing || pass
				if pass && digest != "" {
					anyDigest = true
					namedCurrent = namedCurrent || digest == want
				}
				if ms != "" && pass && implausiblyFast(ms, inf.AccAll) {
					errs.Advise(fmt.Sprintf("%s: %s records exit %s in %sms, below the usual time for this command. A focused or cached run can be this fast. Check which tests ran before relying on this result", name, tid, exit, ms))
				}
				if ms == "" && textx.Slice(row, 2, 12) >= durationRequiredFrom {
					errs.Advise(fmt.Sprintf("%s: %s has an acceptance entry dated %s, on or after %s, that carries no `ms:` duration. adr-verify records one in every entry it writes, so this one was not written by it. Re-run `adr-verify <task.md>`", name, tid, textx.Slice(row, 2, 12), durationRequiredFrom))
				}
				if digest == "" && haveKnown && !known[raw] {
					errs.Append(fmt.Sprintf("%s: %s has an acceptance entry carrying no acceptance-sha256 that is not in the committed file — a row with no digest is legacy evidence, and legacy means already recorded. Re-run `adr-verify <task.md>`, which writes the entry and its digest itself", name, tid))
				}
			}
		}
		if !passing {
			errs.Append(fmt.Sprintf("%s: %s marked done but its Verification Log has no exit-0 entry — run adr-verify, don't hand-declare", where, tid))
			continue
		}
		var latest LatestAcceptanceOut
		if inf.AccAll != "" {
			latest = LatestAcceptance(LatestAcceptanceIn{
				Log: inf.VLog, Digest: want, Command: inf.AccAll,
				Env: in.World.Env, ObjectFormat: in.World.ObjectFormat,
			})
			if namedCurrent && !latest.HadPass {
				errs.Append(fmt.Sprintf("%s: %s marked done but no valid exit-0 entry proves its current Acceptance. Check the row date and commit hash, then re-run `adr-verify <task.md>`", where, tid))
				continue
			}
			if latest.HadPass && latest.Exit != "0" {
				errs.Append(fmt.Sprintf("%s: %s marked done but its latest run of the current Acceptance recorded exit %s. Fix the failure and re-run `adr-verify <task.md>` before claiming done", where, tid, latest.Exit))
				continue
			}
		}
		killed := false
		for _, b := range inf.MLog {
			killed = killed || strings.Contains(b, "mutant killed")
		}
		if !failed && strings.Contains(first, "· exit 0 ·") && !killed {
			errs.Advise(fmt.Sprintf("%s: every Verification Log entry passed, so nothing here shows the fence could fail — the first entry should be the TDD red run. If the work predated the record, say so in the task rather than leaving the log to imply a red-green cycle that did not happen", tid))
		}
		if inf.AccAll != "" && !latest.HadPass {
			legacyNote := ""
			if strings.Contains(inf.AccAll, "\n") {
				legacyNote = " Legacy no-digest evidence cannot prove a multi-line fence."
			}
			changed := " No exit-0 entry names this fence's digest;"
			if anyDigest {
				changed = " Acceptance changed after verification;"
			}
			errs.Append(fmt.Sprintf("%s: %s marked done but no exit-0 entry carries the current Acceptance digest.%s%s re-run `adr-verify <task.md>` to record an entry against the fence as it now stands. ⚠ That run is appended whatever it exits: if the fence no longer passes here — usually an environment it does not set up for itself — fix the fence FIRST, or the log gains a failed run on a task that was done",
				where, tid, legacyNote, changed))
		}
	}
	return VerificationOut{Findings: errs}
}

// ---- check_mutation_evidence ----

// MutationIn is check_mutation_evidence's input.
type MutationIn struct {
	Tasks  []Task
	Readme string
	Errors *report.Findings
}

// MutationOut returns the collector.
type MutationOut struct{ Findings *report.Findings }

func reportUncoveredMechanisms(inf Task, tid string, killed []string, errs *report.Findings) {
	if !inf.RestsOnList || len(inf.RestsOn) == 0 {
		return
	}
	bound := map[string]bool{}
	for _, e := range killed {
		if m := mlogDigestRe.FindStringSubmatch(e); m != nil && m[mlogDigestRe.SubexpIndex("covers")] != "" {
			bound[pyStrip(m[mlogDigestRe.SubexpIndex("covers")])] = true
		}
	}
	for _, name := range inf.RestsOn {
		if bound[name] {
			continue
		}
		errs.Advise(fmt.Sprintf("%s: %s declares `%s` in **Rests-on:** and no `mutant killed` row bound to the current Acceptance digest names it — nothing has shown the fence can fail for that reason. Bind one with `adr-verify <task.md> --mutant <file> --from … --to … --why … --covers '%s'`. This is advice: `done` asks for one killed mutant against the current fence, which this task already has.", inf.fileName(), tid, name, name))
	}
}

// CheckMutationEvidence is check_mutation_evidence (adr-lint 3329): a task with passing acceptance must show its
// fence CAN fail; a task that changed only tests, or a poc/hotfix lane task, is skipped (docs/port/semantics.md).
func CheckMutationEvidence(in MutationIn) MutationOut {
	errs := collector(in.Errors)
	tasks := newTaskSet(in.Tasks)
	for _, tid := range evidencedTaskIDs(tasks, in.Readme) {
		inf, ok := tasks.get(tid)
		if !ok || inf.Human || !TaskNeedsMutant(TaskNeedsMutantIn{Text: inf.Text}).Needs {
			continue
		}
		maxDate := ""
		have := false
		for _, b := range inf.VLog {
			if vlogRe.MatchString(b) {
				d := textx.Slice(b, 2, 12)
				if !have || d > maxDate {
					maxDate, have = d, true
				}
			}
		}
		if !have || maxDate < mutationRequiredFrom {
			continue
		}
		want := acceptanceDigest(inf.AccAll)
		var killed []string
		for _, entry := range inf.MLog {
			if !mlogRe.MatchString(entry) || !strings.Contains(entry, "· mutant killed ·") {
				continue
			}
			if m := mlogDigestRe.FindStringSubmatch(entry); m != nil && m[mlogDigestRe.SubexpIndex("digest")] == want {
				killed = append(killed, entry)
			}
		}
		if len(killed) > 0 {
			reportUncoveredMechanisms(inf, tid, killed, errs)
			continue
		}
		name := inf.fileName()
		if !inf.HasMLog {
			errs.Append(fmt.Sprintf("%s: %s has passing acceptance evidence recorded on or after %s but has no ## Mutation Log section — a fence that passes is not a fence that can fail. Add the section and record a mutant with `adr-verify <task.md> --mutant …`", name, tid, mutationRequiredFrom))
			continue
		}
		var other []string
		for _, b := range inf.MLog {
			if mlogRe.MatchString(b) {
				other = append(other, b)
			}
		}
		detail := "its Mutation Log is empty"
		if len(other) > 0 {
			detail = fmt.Sprintf("its log has %d entry/entries, none of them a `killed` mutant against the current Acceptance digest", len(other))
		}
		errs.Append(fmt.Sprintf("%s: %s has passing acceptance evidence but no `mutant killed` entry — %s. A survived mutant means the fence passed with the mechanism broken; inconclusive means it failed without a failing assertion. Neither is evidence the test binds to anything.", name, tid, detail))
	}
	return MutationOut{Findings: errs}
}
