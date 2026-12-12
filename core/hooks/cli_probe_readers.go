package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

type corpusProbe struct {
	ctx                       context.Context
	root, executable, scratch string
	timeout, sweepBudget      time.Duration
	sweep                     bool
	scrub                     func(string) string
	env                       []string
	couldNotRun, timings      []any
}

func (p *corpusProbe) normal(file string) string {
	if !filepath.IsAbs(file) {
		file = filepath.Join(p.root, file)
	}
	return corpusPublicPath(file, p.root)
}

func (p *corpusProbe) note(reader, why string) {
	p.couldNotRun = append(p.couldNotRun, probeMap{"reader": p.scrub(reader), "why": p.scrub(why)})
}

func (p *corpusProbe) timed(reader, target string, ms int64) {
	var at any
	if target != "" {
		at = p.scrub(target)
	}
	p.timings = append(p.timings, probeMap{"reader": reader, "target": at, "ms": ms})
}

// Bound stdout and stderr together. Cancel instead of parsing a truncated
// prefix that might still happen to be valid JSON.
const probeOutputLimit = 64 << 20

type probeBuffer struct {
	strings.Builder
	used   *atomic.Int64
	cancel context.CancelFunc
}

func (b *probeBuffer) Write(data []byte) (int, error) {
	if b.used.Add(int64(len(data))) > probeOutputLimit {
		b.cancel()
		return len(data), nil
	}
	return b.Builder.Write(data)
}

func (p *corpusProbe) run(timeout time.Duration, input io.Reader, args ...string) (ProcessResult, string, int64) {
	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	var used atomic.Int64
	out, diagnostics := &probeBuffer{used: &used, cancel: cancel}, &probeBuffer{used: &used, cancel: cancel}
	start := time.Now()
	// A sweep owns its active fence separately from its own process group.
	// Give it time to drain the fence when the probe reaches its budget.
	result := RunBounded(Process{Context: ctx, Name: p.executable, Args: args, Dir: p.root, Env: p.env, Stdin: input, Stdout: out, Stderr: diagnostics, Timeout: timeout, Grace: 5 * time.Second})
	ms := time.Since(start).Round(time.Millisecond).Milliseconds()
	if result.WaitPending {
		return result, "reader cleanup could not be confirmed, so its output was not read", ms
	}
	result.Stdout, result.Stderr = out.String(), diagnostics.String()
	var why string
	switch {
	case used.Load() > probeOutputLimit:
		why = "ran, and its output passed the probe's 64 MiB buffer (ENOBUFS), so what it said was not read"
	case result.TimedOut:
		why = fmt.Sprintf("killed at the probe's %ds budget before it finished (ETIMEDOUT); raise the budget", timeout.Round(time.Second)/time.Second)
	case result.Err != nil:
		why = "did not start: " + dcErrorCode(result.Err)
	case result.Signal != "":
		why = "ended by " + result.Signal
	case result.Left || !result.Ended:
		why = "reader left a subprocess running; its answer was not used"
	}
	return result, why, ms
}

func probeFirst(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

func (p *corpusProbe) reader(name, target string, args ...string) probeMap {
	timeout := p.timeout
	if name == "adr-verify --sweep" {
		timeout = p.sweepBudget
	}
	result, why, ms := p.run(timeout, nil, args...)
	return p.readerResult(name, target, result, why, ms)
}

func (p *corpusProbe) readerResult(name, target string, result ProcessResult, why string, ms int64) probeMap {
	p.timed(name, target, ms)
	if target != "" {
		name += " " + target
	}
	if why != "" {
		p.note(name, why)
		return nil
	}
	parsed := probeParse(result.Stdout)
	if parsed == nil {
		p.note(name, fmt.Sprintf("exit %d, no JSON: %s", result.Code, probeFirst(result.Stderr)))
	}
	return parsed
}

func (p *corpusProbe) session() probeMap {
	input, _ := json.Marshal(probeMap{"hook_event_name": "SessionStart", "source": "startup", "session_id": fmt.Sprintf("corpus-probe-%d", os.Getpid()), "cwd": p.root})
	// A user's other installed versions are unrelated to the corpus and
	// can put private home-directory details into SessionStart notices.
	hook := *p
	hook.env = append(slices.Clip(p.env), "HOME="+p.scratch, "USERPROFILE="+p.scratch)
	result, why, ms := hook.run(p.timeout, strings.NewReader(string(input)), "hook", "SessionStart")
	p.timed("SessionStart", "", ms)
	if why != "" {
		p.note("SessionStart", why)
		return nil
	}
	if result.Code != 0 {
		p.note("SessionStart", fmt.Sprintf("exit %d: %s", result.Code, probeFirst(result.Stderr)))
		return nil
	}
	said := probeParse(result.Stdout)
	if said == nil && strings.TrimSpace(result.Stdout) != "" {
		p.note("SessionStart", "printed no JSON: "+probeFirst(result.Stdout))
		return nil
	}
	lines := []any{}
	for _, line := range strings.Split(probeString(probeObject(said["hookSpecificOutput"])["additionalContext"]), "\n") {
		if line != "" {
			lines = append(lines, p.scrub(line))
		}
	}
	return probeMap{"exit": result.Code, "lines": lines}
}

func (p *corpusProbe) taskAnswer(target string, raw probeMap) probeMap {
	entry := probeMap{"tasksDir": target, "ready": nil, "undecided": raw["undecided"], "unreadable": nil, "foreign": nil, "duplicates": nil}
	if raw == nil {
		return entry
	}
	if raw["ready"] != nil {
		ready := []any{}
		for _, v := range probeArray(raw["ready"]) {
			t := probeObject(v)
			row := probeMap{"id": t["id"], "path": p.normal(probeString(t["path"])), "unproven": nil}
			if s := probeString(t["unproven"]); s != "" {
				row["unproven"] = p.scrub(s)
			}
			ready = append(ready, row)
		}
		entry["ready"] = ready
	}
	unreadable, foreign, duplicates := []any{}, []any{}, []any{}
	for _, v := range probeArray(raw["stopped"]) {
		task := probeObject(v)
		file := p.normal(probeString(task["path"]))
		if task["unreadable"] != nil && task["unreadable"] != false {
			unreadable = append(unreadable, file)
		}
		if task["foreign"] != nil && task["foreign"] != false {
			foreign = append(foreign, file)
		}
		if task["duplicate"] != nil {
			duplicates = append(duplicates, p.paths(task["duplicate"]))
		}
	}
	entry["unreadable"], entry["foreign"], entry["duplicates"] = unreadable, foreign, duplicates
	return entry
}

func (p *corpusProbe) paths(files any) []any {
	out := []any{}
	for _, v := range probeArray(files) {
		out = append(out, p.normal(probeString(v)))
	}
	return out
}

func (p *corpusProbe) workSummary(answer probeMap) probeMap {
	if answer == nil {
		return nil
	}
	out := probeMap{}
	for _, key := range []string{"look", "records", "accepted", "tasks", "tasksNotOnDisk", "tasksUninspected", "specs", "next"} {
		out[key] = answer[key]
	}
	for name, field := range map[string]string{
		"ready": "tasksWithoutEvidence", "unbacked": "unbackedDoneClaims",
		"underUndecided": "tasksUnderAnUndecidedRecord", "retirable": "retirableInActiveCorpus",
		"readinessUnproven": "readinessUnproven", "unmarkedArchives": "unmarkedArchives",
		"readyButClaimedDone": "readyButClaimedDone", "unprovenSpecs": "unprovenSpecs", "uncoveredReadySpecs": "uncoveredReadySpecs",
	} {
		if probeArray(answer[field]) == nil {
			out[name] = nil
		} else {
			out[name] = p.paths(answer[field])
		}
	}
	for _, key := range []string{"partialBecause", "notRead"} {
		entries := []any{}
		for _, v := range probeArray(answer[key]) {
			e := probeObject(v)
			row := probeMap{"file": p.normal(probeString(e["file"]))}
			if key == "partialBecause" {
				row["reason"] = nil
				if reason, ok := e["reason"].(string); ok {
					row["reason"] = p.scrub(reason)
				}
			}
			entries = append(entries, row)
		}
		out[key] = entries
	}
	return out
}

func (p *corpusProbe) stateSummary(answer probeMap) probeMap {
	if answer == nil {
		return nil
	}
	out := probeMap{"look": answer["look"], "read": answer["read"], "governing": answer["governing"], "contested": probeCount(answer["contested"]), "danglingSupersession": answer["danglingSupersession"], "governingNothing": nil}
	if entries := probeArray(answer["governingNothing"]); entries != nil {
		for _, v := range entries {
			if e := probeObject(v); e != nil {
				e["file"] = p.normal(probeString(e["file"]))
			}
		}
		out["governingNothing"] = entries
	}
	return out
}

func probeDisagreements(next []any, work probeMap) []any {
	out := []any{}
	if !probeObservedWork(work) {
		return nil
	}
	unread, offered, answered, ready := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, dir := range probeStrings(work["readinessUnproven"], "") {
		unread[dir] = true
	}
	tasks := dcOrdered(probeStrings(work["ready"], ""))
	for _, file := range tasks {
		offered[file] = true
	}
	for _, v := range next {
		entry := probeObject(v)
		dir := probeString(entry["tasksDir"])
		if entry["ready"] == nil || entry["undecided"] == true || unread[dir] {
			continue
		}
		answered[dir] = true
		for _, t := range probeArray(entry["ready"]) {
			task := probeObject(t)
			file := probeString(task["path"])
			ready[file] = true
			if !offered[file] {
				out = append(out, probeMap{"task": file, "adrNext": "ready", "workNext": "not offered", "adrNextSays": task["unproven"]})
			}
		}
	}
	for _, file := range tasks {
		if answered[path.Dir(file)] && !ready[file] {
			out = append(out, probeMap{"task": file, "adrNext": "not ready", "workNext": "ready"})
		}
	}
	return out
}

func (p *corpusProbe) collect() probeMap {
	p.scrub = probeDefaultScrubber(p.root)
	p.couldNotRun, p.timings = []any{}, []any{}
	p.env = environ(map[string]string{
		"QUALITY_HARNESS_QH_BIN": p.executable, "CLAUDE_PLUGIN_DATA": filepath.Join(p.scratch, "data"),
		"TMPDIR": p.scratch, "TMP": p.scratch, "TEMP": p.scratch, "QUALITY_HARNESS_STATE_DIR": filepath.Join(p.scratch, "state"), "QUALITY_HARNESS_NO_MRW": "1",
	})
	readersStart, nativeStart := probeFingerprint(p.executable)
	loadStart := sampleCheckLoad()
	corpus := dcQueryCorpus(p.root, trackedPaths(p.root))
	records, undecided := []any{}, []any{}
	var dirs, frozen, live []string
	var candidates []probeCandidate
	for _, r := range corpus.records {
		row := probeMap{"file": p.normal(r.file), "id": nil, "status": nil, "kind": nil, "frozen": r.standing.frozen}
		if r.hasID {
			row["id"] = r.id
		}
		if r.standing.hasStatus {
			row["status"] = p.scrub(r.standing.status)
		}
		if r.standing.kind != "" {
			row["kind"] = r.standing.kind
		}
		if len(r.enforcedBy) > 0 {
			enforcement := []any{}
			for _, s := range r.enforcedBy {
				enforcement = append(enforcement, p.scrub(s))
			}
			row["enforcedBy"] = enforcement
		}
		records = append(records, row)
		dirs = append(dirs, filepath.Dir(r.file))
		for _, task := range r.taskFiles {
			if r.standing.frozen {
				frozen = append(frozen, filepath.Dir(task))
			} else {
				live = append(live, filepath.Dir(task))
			}
		}
		candidates = append(candidates, probeCandidate{file: r.file, tasks: r.taskFiles, frozen: r.standing.frozen})
	}
	for _, r := range corpus.unreadable {
		candidates = append(candidates, probeCandidate{file: r.file, tasks: r.taskFiles, reason: r.reason, undecided: true})
		if r.alias {
			continue
		}
		reason := r.reason
		if reason == "" {
			reason = dcUndecidedReason(r)
		}
		row := probeMap{"file": p.normal(r.file), "status": nil, "reason": p.scrub(reason)}
		if r.status != "" {
			row["status"] = p.scrub(r.status)
		}
		undecided = append(undecided, row)
	}
	for _, file := range corpus.notRecognised {
		candidates = append(candidates, probeCandidate{file: file, undecided: true})
	}

	lint, source := p.lint(candidates)
	work := p.workSummary(p.reader("work-next", "", "work-next", "--json"))
	state := p.stateSummary(p.reader("adr-state", "", "adr-state", "--json"))
	for _, v := range probeArray(work["partialBecause"]) {
		row := probeObject(v)
		if strings.Contains(probeString(row["reason"]), "is one no reader parses") {
			lint = append(lint, probeMap{"file": row["file"], "exit": nil, "verdict": "unread", "reason": row["reason"], "undecided": true})
		}
	}
	frozenDirs := []any{}
	for _, dir := range dcOrdered(frozen) {
		frozenDirs = append(frozenDirs, p.normal(dir))
	}
	next := p.taskAnswers(dcOrdered(live), p.run)
	session := p.session()
	roots, reports := []any{}, []any{}
	dirs = dcOrdered(dirs)
	for _, dir := range dirs {
		target := p.normal(dir)
		roots = append(roots, target)
		r := p.reader("corpus-report", target, "corpus-report", dir, "--json")
		reports = append(reports, probeMap{"root": target, "totals": r["totals"], "records": r["records"], "unreadableDirs": r["unreadableDirs"]})
	}
	var sweeps []any
	if p.sweep {
		sweeps = []any{}
		for _, dir := range dirs {
			target := p.normal(dir)
			r := p.reader("adr-verify --sweep", target, "adr-verify", "--sweep", dir, "--json", "--timeout", "60")
			row := probeMap{"root": target}
			if r == nil {
				row["buckets"] = nil
			} else {
				for _, k := range []string{"claims", "held", "false", "superseded", "unrunnable"} {
					row[k] = r[k]
				}
			}
			sweeps = append(sweeps, row)
		}
	}
	if p.ctx.Err() != nil {
		return nil
	}
	load := probeMap{"start": loadStart, "end": sampleCheckLoad(), "cores": runtime.NumCPU()}
	readers, native := probeFingerprint(p.executable)
	if !reflect.DeepEqual(readersStart, readers) {
		readers["moved"] = true
	}
	if session == nil {
		native = probeUnproven("native SessionStart did not produce a successful observation")
	} else if !reflect.DeepEqual(nativeStart, native) {
		native = probeUnproven("the native binary or its source identity changed during the probe")
	}
	var version any
	if manifest, err := checkReadObject(filepath.Join(pluginRoot(), ".claude-plugin", "plugin.json")); err == nil {
		version = strOr(manifest.Get("version"))
	}
	meta := probeMap{"version": version, "sha256": readers["sha256"], "readers": readers, "native": native, "adrLintSource": source,
		"date": time.Now().UTC().Format(time.DateOnly), "platform": runtime.GOOS + " " + runtime.GOARCH, "go": runtime.Version(), "node": nil, "python": nil}
	slowest := slices.Clone(p.timings)
	slices.SortStableFunc(slowest, func(a, b any) int { return int(probeObject(b)["ms"].(int64) - probeObject(a)["ms"].(int64)) })
	return probeMap{"probe": meta, "root": ".", "look": corpus.look, "corpora": roots, "records": records, "undecided": undecided,
		"workNext": work, "frozenTaskDirs": frozenDirs, "adrState": state, "adrNext": next, "adrLint": lint, "sessionStart": session,
		"corpusReport": reports, "sweep": sweeps, "disagreements": probeDisagreements(next, work), "couldNotRun": p.couldNotRun, "timings": p.timings, "load": load, "slowest": slowest[:min(5, len(slowest))]}
}
