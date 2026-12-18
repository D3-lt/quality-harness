package next

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"adrlint/corpus"
	"adrlint/recordfs"
)

// The two entries of adr-next (main 1735-1883, report_corpus 1574-1659, answer_batch 1891-1957, entry 1960-1969).

//go:embed doc.txt
var doc string

// MainIn is one run of adr-next: its arguments (sys.argv[1:]), the outside, standard input (read by --batch only),
// the running binary's path for --version, and who takes the inputs of a lock answer kept in adr.index (nil: nobody).
type MainIn struct {
	Env     corpus.Env
	Args    []string
	Stdin   io.Reader
	Exe     string
	Adopter Adopter
}

// MainOut is what the run printed and its exit code.
type MainOut struct {
	Stdout, Stderr string
	Code           int
}

// Main is entry(): --batch, or the single call. --version wins beside anything.
func Main(in MainIn) MainOut {
	if contains(in.Args, "--batch") && !contains(in.Args, "--version") {
		if len(in.Args) != 1 {
			return MainOut{Stderr: "adr-next: --batch takes no other argument; the directories are a JSON array on standard input.\n", Code: 1}
		}
		return batch(in)
	}
	return query(in, in.Args, nil, false)
}

// query is one main() in a process of its own: sys.exit inside it ends it with that code.
func query(in MainIn, args []string, scan *queryScan, ci bool) MainOut {
	r := newRun(in.Env, in.Exe)
	r.adopt = in.Adopter
	r.scan = scan
	return r.answer(args, ci)
}

func (r *run) answer(args []string, ci bool) (out MainOut) {
	defer func() {
		if p := recover(); p != nil {
			e, ok := p.(exitCode)
			if !ok {
				panic(p)
			}
			out = MainOut{Stdout: r.out.String(), Stderr: r.err.String(), Code: e.code}
		}
	}()
	code := r.main(args, ci)
	return MainOut{Stdout: r.out.String(), Stderr: r.err.String(), Code: code}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// main is main().
func (r *run) main(argv []string, ci bool) int {
	if compactRequest(argv) && (ci || !contains(argv, "--version")) {
		path, ref, ok := compactArgs(argv)
		if !ok {
			r.eprint("usage: adr-next CORPUS (--brief | --task ADR-001/T1) [--json]")
			if ci {
				return 2
			}
			return 1
		}
		return r.compact(pyPath(path), ref)
	}
	if contains(argv, "--version") {
		r.print(recordfs.GateIdentity(recordfs.GateIdentityIn{Env: r.env, Tool: "adr-next", Exe: r.exe}).Text)
		return 0
	}
	if contains(argv, "--help") || contains(argv, "-h") {
		r.print(doc)
		return 0
	}
	var args []string
	flags := map[string]bool{}
	for _, a := range argv {
		if strings.HasPrefix(a, "--") {
			if a != "--all" && a != "--json" {
				r.eprint("unknown option: " + a)
				return 1
			}
			flags[a] = true
		} else {
			args = append(args, a)
		}
	}
	if len(args) != 1 {
		r.eprint(strings.Split(strings.TrimSpace(doc), "\n\n")[1])
		return 1
	}
	target := pyPath(args[0])
	check := ownerCheck{ci: ci}
	// An explicit record can resolve by filename alone. CI must also know
	// that it can read that input, even if no tasks directory is found.
	if ci && r.isFile(target) {
		data, err := r.env.ReadFile(corpus.ReadFileIn{Path: target})
		if err != nil {
			r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(target), osReason(err)))
			return 4
		}
		if bytes.IndexByte(data.Data, 0) >= 0 {
			r.eprint("[adr-next] could not run: " + r.homeShown(target) + " holds a NUL byte, so it is not text")
			return 4
		}
		// Cleaning a path through ".." can change the file behind a symlink.
		if path := filepath.FromSlash(target); filepath.Clean(path) == path {
			check.path, _ = filepath.Abs(path)
			check.data = data
		}
	}
	tasksDir, err := r.resolveTasksDir(target)
	if ci && err != nil {
		r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(pyParent(target)), osReason(err)))
		return 4
	}
	if tasksDir == "" {
		if !r.exists(target) {
			r.eprint("adr-next: no such file or directory: " + r.homeShown(args[0]))
			return 1
		}
		if ci && !r.isFile(target) {
			r.eprint("[adr-next] could not run: " + r.homeShown(target) + " is not a regular file")
			return 4
		}
		said := fmt.Sprintf("adr-next: %s owns no tasks directory, so there is nothing to sequence. A record's tasks live in `tasks/` beside it, or in `<record>/tasks/`.", r.homeShown(args[0]))
		if flags["--json"] {
			r.print(dumps(object{{"tasks_dir", nil}, {"ready", []any{}}, {"done", []any{}}, {"blocked", []any{}}, {"stopped", []any{}},
				{"status", nil}, {"undecided", nil}, {"owner_unreadable", false}, {"owner_missing", nil}, {"note", said}}, true))
			return 3
		}
		r.print(said)
		if ci {
			return 3
		}
		return 0
	}
	set := r.load(tasksDir)
	if set.len() == 0 && tasksDir == target {
		if records, unreadable := r.corpusRecords(target, nil); len(records) > 0 || len(unreadable) > 0 {
			return r.reportCorpus(records, unreadable, flags, ci)
		}
	}
	if set.len() == 0 {
		r.eprint("adr-next: no task files in " + tasksDir)
		if ci {
			return 3
		}
		return 1
	}
	own := r.owningRecord(tasksDir, "", check)
	ownerUnreadable := own.found && !own.hasStatus
	ownerMissing := !own.found
	undecided := recordUndecided(own.status, own.hasStatus)
	if undecided != nil && *undecided {
		r.eprint(fmt.Sprintf("adr-next: the record owning these tasks is **%s**, not Accepted — a record is a work order only once it is Accepted, so what follows is a reading of its PLAN, not of work anyone has decided to do.", own.status))
	}
	b := r.classify(set, r.corpusDir(tasksDir))
	if ownerUnreadable && len(b.ready) > 0 {
		r.eprint(fmt.Sprintf("adr-next: the record owning these tasks was found but could not be read as one (%s), so whether it is Accepted is UNKNOWN — its ready task(s) below may not be a work order.", own.why))
	}
	if ownerMissing && len(b.ready) > 0 {
		r.eprint("adr-next: no record owning these tasks was found beside them, so whether they are a work order is UNKNOWN — the ready task(s) below may not be one.")
	}
	verdict := 3
	if len(b.ready) > 0 {
		verdict = 0
	}
	if ci && r.unreadableInputs(own, b) {
		verdict = 4
	}
	if flags["--json"] {
		var because any
		if ownerUnreadable {
			because = own.why
		}
		r.print(dumps(object{{"tasks_dir", tasksDir}, {"ready", infoList(b.ready)}, {"done", infoList(b.done)},
			{"blocked", infoList(b.blocked)}, {"stopped", infoList(b.stopped)}, {"status", statusValue(own)},
			{"undecided", boolOrNull(undecided)}, {"owner_unreadable", ownerUnreadable}, {"owner_unreadable_because", because},
			{"owner_missing", ownerMissing}}, true))
		return verdict
	}
	if flags["--all"] {
		for _, inf := range b.done {
			r.print(fmt.Sprintf("done     %s  %s%s", inf.ID, shown(inf.Goal, 160), humanProofNote(inf)))
		}
		for _, inf := range b.ready {
			r.print(fmt.Sprintf("READY    %s  %s%s", inf.ID, shown(inf.Goal, 160), unprovenNote(inf)))
		}
		for _, inf := range b.blocked {
			r.print(fmt.Sprintf("blocked  %s  %s  (waiting on %s)", inf.ID, shown(inf.Goal, 160), strings.Join(inf.BlockedBy, ", ")))
		}
		for _, inf := range b.stopped {
			r.print(fmt.Sprintf("stopped  %s  %s  (%s)", inf.ID, shown(inf.Goal, 160), shown(deref(inf.StoppedBy), 160)))
		}
		return verdict
	}
	if len(b.ready) == 0 {
		if len(b.blocked) == 0 && len(b.stopped) == 0 {
			r.print(fmt.Sprintf("All %d task(s) carry exit-0 evidence for their current Acceptance.", len(b.done)))
			return verdict
		}
		switch {
		case len(b.stopped) > 0 && len(b.blocked) > 0:
			r.eprint("Nothing is ready: some tasks are blocked and some are stopped.")
		case len(b.stopped) > 0:
			r.eprint("Nothing is ready: every remaining task is stopped.")
		default:
			r.eprint("Nothing is ready: every remaining task is blocked.")
		}
		for _, inf := range b.stopped {
			r.eprint(fmt.Sprintf("  %s was stopped: %s", inf.ID, quoted(deref(inf.StoppedBy))))
		}
		for _, inf := range b.blocked {
			r.eprint(fmt.Sprintf("  %s waits on %s", inf.ID, strings.Join(inf.BlockedBy, ", ")))
		}
		return verdict
	}
	inf := b.ready[0]
	arg := shlexQuote(inf.Path)
	r.print(fmt.Sprintf("Next: %s — %s", inf.ID, quoted(inf.Goal)))
	r.print("  file: " + inf.Path)
	if inf.Unproven != nil && *inf.Unproven != "" {
		r.print("  ⚠ this task " + *inf.Unproven)
	}
	if inf.HumanObserved {
		r.print(fmt.Sprintf("  acceptance: human-observed — sign off with `adr-verify %s --human \"<who observed what>\"`", arg))
	} else if inf.Acceptance != nil && *inf.Acceptance != "" {
		r.print("  acceptance: " + quoted(*inf.Acceptance))
		r.print("  prove it:   adr-verify " + arg)
	}
	if len(b.ready) > 1 {
		ids := make([]string, 0, len(b.ready)-1)
		for _, i := range b.ready[1:] {
			ids = append(ids, i.ID)
		}
		r.print("  also ready: " + strings.Join(ids, ", "))
	}
	return verdict
}

func statusValue(o owner) any {
	if !o.hasStatus {
		return nil
	}
	return o.status
}

// corpusDir is the parent of the record's own folder when it is a directory, "" (None) otherwise.
func (r *run) corpusDir(tasksDir string) string {
	if d := pyParent(pyParent(tasksDir)); r.isDir(d) {
		return d
	}
	return ""
}

func unprovenNote(inf Info) string {
	if inf.Unproven == nil || *inf.Unproven == "" {
		return ""
	}
	return "  (" + *inf.Unproven + ")"
}

func humanProofNote(inf Info) string {
	steps := inf.UnsignedHumanProof
	if len(steps) == 0 {
		return ""
	}
	verb := "name"
	if len(steps) == 1 {
		verb = "names"
	}
	return fmt.Sprintf("  (%s %s [proof: human: …] and no human-observed sign-off is recorded)", strings.Join(steps, ", "), verb)
}

// reportCorpus is report_corpus: the answer for a whole corpus, grouped by record.
func (r *run) reportCorpus(records []corpusRecord, unreadable []unreadableRecord, flags map[string]bool, ci bool) int {
	type answer struct {
		name string
		b    buckets
	}
	var answers []answer
	var recordsJSON object
	anyReady := false
	incomplete := len(unreadable) > 0
	for _, rec := range records {
		name := pyName(rec.dir)
		b := r.classify(rec.set, r.corpusDir(rec.tasksDir))
		own := r.owningRecord(rec.tasksDir, rec.dir, ownerCheck{ci: ci})
		if ci && r.unreadableInputs(own, b) {
			incomplete = true
		}
		undecided := recordUndecided(own.status, own.hasStatus)
		if flags["--json"] {
			recordsJSON = append(recordsJSON, member{name, object{{"tasks_dir", rec.tasksDir}, {"ready", infoList(b.ready)},
				{"done", infoList(b.done)}, {"blocked", infoList(b.blocked)}, {"stopped", infoList(b.stopped)},
				{"status", statusValue(own)}, {"undecided", boolOrNull(undecided)}}})
		} else {
			answers = append(answers, answer{name, b})
		}
		if undecided != nil && *undecided && len(b.ready) > 0 {
			r.eprint(fmt.Sprintf("adr-next: %s is **%s**, not Accepted — its task(s) below are a reading of its PLAN, not work anyone has decided to do.", name, own.status))
		}
		if undecided == nil && len(b.ready) > 0 {
			r.eprint(fmt.Sprintf("adr-next: %s's owning record could not be read, so whether it is Accepted is UNKNOWN — its task(s) below may not be a work order.", name))
		}
		anyReady = anyReady || len(b.ready) > 0
	}
	for _, u := range unreadable {
		r.eprint(fmt.Sprintf("adr-next: COULD NOT READ %s (%s) — it is not counted as holding nothing, because this tool did not look inside it.", u.name, u.why))
	}
	verdict := 3
	if ci && incomplete {
		verdict = 4
	} else if anyReady {
		verdict = 0
	} else if len(unreadable) > 0 {
		verdict = 1
	}
	if flags["--json"] {
		unread := []any{}
		for _, u := range unreadable {
			unread = append(unread, object{{"name", u.name}, {"why", u.why}})
		}
		if recordsJSON == nil {
			recordsJSON = object{}
		}
		r.print(dumps(object{{"records", recordsJSON}, {"unreadable", unread}}, true))
		return verdict
	}
	total := 0
	for _, a := range answers {
		for _, inf := range a.b.ready {
			r.print(fmt.Sprintf("%s  READY    %s  %s%s", a.name, inf.ID, shown(inf.Goal, 160), unprovenNote(inf)))
		}
		total += len(a.b.ready)
		if !flags["--all"] {
			continue
		}
		for _, inf := range a.b.done {
			r.print(fmt.Sprintf("%s  done     %s  %s%s", a.name, inf.ID, shown(inf.Goal, 160), humanProofNote(inf)))
		}
		for _, inf := range a.b.blocked {
			r.print(fmt.Sprintf("%s  blocked  %s  %s  (waiting on %s)", a.name, inf.ID, shown(inf.Goal, 160), strings.Join(inf.BlockedBy, ", ")))
		}
		for _, inf := range a.b.stopped {
			r.print(fmt.Sprintf("%s  stopped  %s  %s  (%s)", a.name, inf.ID, shown(inf.Goal, 160), shown(deref(inf.StoppedBy), 160)))
		}
	}
	unread := ""
	if len(unreadable) > 0 {
		unread = fmt.Sprintf(", %d unreadable", len(unreadable))
	}
	switch {
	case anyReady:
		r.print(fmt.Sprintf("%d record(s) with tasks, %d ready%s.", len(records), total, unread))
	case len(unreadable) > 0:
		r.eprint(fmt.Sprintf("%d record(s) with tasks, none ready%s — so whether anything is ready is UNKNOWN, not no.", len(records), unread))
	default:
		r.eprint(fmt.Sprintf("%d record(s) with tasks, none ready.", len(records)))
	}
	return verdict
}

// batch is answer_batch: each directory of the JSON array on standard input answered as `adr-next <dir> --json` in a
// process of its own would answer it, one frame per line.
func batch(in MainIn) MainOut {
	refuse := MainOut{Stderr: "adr-next: --batch reads a JSON array of directory strings, as UTF-8, on standard input.\n", Code: 1}
	var data []byte
	if in.Stdin != nil {
		var err error
		if data, err = io.ReadAll(in.Stdin); err != nil {
			return refuse
		}
	}
	var asked []any
	if !utf8.Valid(data) || json.Unmarshal(data, &asked) != nil || asked == nil {
		return refuse
	}
	dirs := make([]string, len(asked))
	for i, a := range asked {
		s, ok := a.(string)
		if !ok {
			return refuse
		}
		dirs[i] = s
	}
	var scan *queryScan
	if len(dirs) > 1 {
		scan = newQueryScan(in.Env)
	}
	var out strings.Builder
	for i, dir := range dirs {
		said, ok := batchQuery(in, dir, scan)
		if !ok {
			return MainOut{Stdout: out.String(), Code: 1}
		}
		out.WriteString(dumps(object{{"i", i}, {"dir", dir}, {"status", said.Code}, {"warned", false},
			{"stdout", said.Stdout}, {"stderr", said.Stderr}}, false) + "\n")
	}
	return MainOut{Stdout: out.String()}
}

// batchQuery is one frame's query; a query that ends any other way than with an exit code ends the batch.
func batchQuery(in MainIn, dir string, scan *queryScan) (said MainOut, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	return query(in, []string{dir, "--json"}, scan, false), true
}
