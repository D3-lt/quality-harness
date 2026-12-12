package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Reports from older installations may omit any group. A missing observation
// stays distinct from a reader returning an empty list or a count of zero.
type probeMap = map[string]any

func probeParse(s string) probeMap {
	var obj probeMap
	if json.Unmarshal([]byte(s), &obj) != nil {
		return nil
	}
	return obj
}

func probeObject(v any) probeMap { x, _ := v.(probeMap); return x }
func probeArray(v any) []any     { x, _ := v.([]any); return x }
func probeString(v any) string   { s, _ := v.(string); return s }
func probeCount(v any) any {
	if a, ok := v.([]any); ok {
		return len(a)
	}
	return nil
}
func probeShow(v any, missing string) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return jsNumber(x)
	default:
		return missing
	}
}
func probeStrings(values any, field string) []string {
	out := []string{}
	for _, v := range probeArray(values) {
		if field != "" {
			v = probeObject(v)[field]
		}
		out = append(out, probeShow(v, "null"))
	}
	return out
}

func probeReadReport(name string) probeMap {
	b, err := os.ReadFile(name)
	var report any
	var why string
	switch {
	case err != nil:
		why = dcErrorCode(err)
	case json.Unmarshal(b, &report) != nil:
		why = "not valid JSON"
	case probeObject(report) == nil:
		why = "not a JSON object"
	default:
		return probeObject(report)
	}
	fmt.Fprintf(os.Stderr, "corpus-probe: %s is not a report (%s)\n", visiblePath(corpusPublicPath(resolvePath(name), resolvePath("."))), why)
	return nil
}

func probeWriteJSON(x any) int {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(x); err != nil {
		fmt.Fprintln(os.Stderr, "corpus-probe: could not write report:", err)
		return 3
	}
	return 0
}

const probeUsage = `usage: corpus-probe [<repo-root>] [--json] [--sweep] [--timeout <seconds>] [--sweep-budget <seconds>]
       corpus-probe --diff <before.json> <after.json>
       corpus-probe --attest <label> <report.json> [--since <earlier.json>]`

// RunCorpusProbeCLI samples the installed readers. Only an explicit --sweep
// opts into running acceptance commands supplied by the target repository.
func RunCorpusProbeCLI(args []string) int {
	usage := func() int { fmt.Fprintln(os.Stderr, probeUsage); return 2 }
	p := corpusProbe{root: ".", timeout: 120 * time.Second, sweepBudget: 30 * time.Minute}
	asJSON := false
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		switch arg {
		case "-h", "--help":
			fmt.Println(probeUsage)
			return 0
		case "--json":
			asJSON = true
		case "--sweep":
			p.sweep = true
		case "--timeout", "--sweep-budget":
			if len(args) == 0 {
				return usage()
			}
			seconds, err := strconv.ParseFloat(args[0], 64)
			if err != nil || math.IsNaN(seconds) || seconds <= 0 || seconds >= float64(math.MaxInt64)/float64(time.Second) {
				return usage()
			}
			budget := max(time.Nanosecond, time.Duration(seconds*float64(time.Second)))
			if arg == "--timeout" {
				p.timeout = budget
			} else {
				p.sweepBudget = budget
			}
			args = args[1:]
		case "--diff":
			if len(args) != 2 || args[0] == "" || args[1] == "" {
				return usage()
			}
			before := probeReadReport(args[0])
			if before == nil {
				return 2
			}
			after := probeReadReport(args[1])
			if after == nil {
				return 2
			}
			fmt.Println(strings.Join(probeDiff(before, after, probeDefaultScrubber("")), "\n"))
			return 0
		case "--attest":
			if (len(args) != 2 && (len(args) != 4 || args[2] != "--since" || args[3] == "")) || args[0] == "" || args[1] == "" {
				return usage()
			}
			report := probeReadReport(args[1])
			if report == nil {
				return 2
			}
			var earlier probeMap
			if len(args) == 4 {
				earlier = probeReadReport(args[3])
				if earlier == nil {
					return 2
				}
			}
			return probeWriteJSON(probeAttest(report, args[0], earlier))
		default:
			if strings.HasPrefix(arg, "--") {
				return usage()
			}
			p.root = arg
		}
	}
	var err error
	if p.root, err = filepath.EvalSymlinks(resolvePath(p.root)); err != nil || !isDir(p.root) {
		fmt.Fprintln(os.Stderr, "corpus-probe: could not run: the corpus root is not an accessible directory")
		return 3
	}
	if p.executable, err = os.Executable(); err != nil {
		fmt.Fprintln(os.Stderr, "corpus-probe: could not locate the running executable")
		return 3
	}
	if p.scratch, err = os.MkdirTemp("", "qh-corpus-probe-"); err != nil {
		fmt.Fprintf(os.Stderr, "corpus-probe: could not run: the temp directory (TMPDIR, or TEMP on Windows) could not be used (%s). To avoid writing into the corpus, the probe keeps adr-lint's advice note and the SessionStart hook's state in its own scratch directory there. Point TMPDIR (TEMP on Windows) at a writable directory.\n", dcErrorCode(err))
		return 3
	}
	defer os.RemoveAll(p.scratch)
	p.scratch = resolvePath(p.scratch)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p.ctx = ctx
	report := p.collect()
	if ctx.Err() != nil {
		fmt.Fprintln(os.Stderr, "corpus-probe: interrupted before all readers finished")
		return 130
	}
	if asJSON {
		return probeWriteJSON(report)
	}
	fmt.Println(probeSummary(report))
	return 0
}

func probeSummary(report probeMap) string {
	meta := probeObject(report["probe"])
	load := probeObject(report["load"])
	cores, _ := load["cores"].(int)
	corpora := strings.Join(probeStrings(report["corpora"], ""), ", ")
	if corpora == "" {
		corpora = "(none)"
	}
	lines := []string{}
	say := func(format string, args ...any) { lines = append(lines, probeOneLine(fmt.Sprintf(format, args...))) }
	say("corpus-probe %s (sha256 %.12s…) — look: %s", probeShow(meta["version"], "unknown"), probeShow(meta["sha256"], "unknown"), report["look"])
	say("corpora: %s", corpora)
	say("%s", checkLoadLine(load["start"], load["end"], cores))
	if w := probeObject(report["workNext"]); probeObservedWork(w) {
		say("work-next: %v record(s), %v accepted, %v task file(s); ready %d, retirable %s", w["records"], w["accepted"], w["tasks"], len(probeArray(w["ready"])), probeShow(probeCount(w["retirable"]), "unknown"))
	} else if w != nil {
		say("work-next: readiness unknown")
	} else {
		say("work-next: could not run")
	}
	if a := probeObject(report["adrState"]); a != nil {
		say("adr-state: %v read, %v governing", a["read"], a["governing"])
	} else {
		say("adr-state: could not run")
	}
	for _, v := range probeArray(report["adrNext"]) {
		entry := probeObject(v)
		ready := "could not run"
		if ids := probeStrings(entry["ready"], "id"); entry["ready"] != nil {
			ready = strings.Join(ids, ", ")
			if len(ids) == 0 {
				ready = "(none)"
			}
		}
		say("adr-next %s: ready %s", entry["tasksDir"], ready)
	}
	for _, v := range probeArray(report["adrLint"]) {
		entry := probeObject(v)
		suffix := ""
		if n := len(probeArray(entry["advice"])); n > 0 {
			suffix = fmt.Sprintf(" · %d advice line(s)", n)
		}
		say("adr-lint %s: %s%s", entry["file"], probeShow(entry["verdict"], "could not run"), suffix)
	}
	if s := probeObject(report["sessionStart"]); s != nil {
		say("SessionStart: %d line(s)", len(probeArray(s["lines"])))
	} else {
		say("SessionStart: could not run")
	}
	for _, v := range probeArray(report["sweep"]) {
		e := probeObject(v)
		value := func(k string) string { return probeShow(e[k], "?") }
		say("sweep %s: %s claim(s) — held %s, false %s, superseded %s, unrunnable %s", e["root"], value("claims"), value("held"), value("false"), value("superseded"), value("unrunnable"))
	}
	if differences := probeArray(report["disagreements"]); differences == nil || !probeObservedWork(probeObject(report["workNext"])) {
		say("disagreements between readers: unknown (work-next readiness was not observed)")
	} else if len(differences) > 0 {
		say("DISAGREEMENTS between readers:")
		for _, v := range differences {
			e := probeObject(v)
			extra := ""
			if s := probeString(e["adrNextSays"]); s != "" {
				extra = " — " + s
			}
			say("  %s: adr-next %s, work-next %s%s", e["task"], e["adrNext"], e["workNext"], extra)
		}
	} else {
		say("no disagreements between readers")
	}
	if failures := probeArray(report["couldNotRun"]); len(failures) > 0 {
		say("COULD NOT RUN:")
		for _, v := range failures {
			e := probeObject(v)
			say("  %s: %s", e["reader"], e["why"])
		}
	}
	return strings.Join(lines, "\n")
}
