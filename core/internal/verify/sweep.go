package verify

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"adrlint/checks/adr"
	checksio "adrlint/checks/io"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"github.com/D3-lt/quality-harness/core/hooks"
)

const (
	sweepEnv = "QUALITY_HARNESS_SWEEPING"
	reentry  = "[adr-verify] refusing to sweep from inside a sweep"
)

var (
	claim  = regexp.MustCompile("^- \\d{4}-\\d{2}-\\d{2} · " + rows.SHAField + " · exit 0 · `[^`]+` · acceptance-sha256:([0-9a-f]{64})(?: · [^\\n]*)?\\s*$")
	number = regexp.MustCompile(`\d+`)
)

type finding struct{ task, reason string }
type survey struct {
	held                                    int
	failing, superseded, unrunnable, unread []finding
	unlisted                                []string
}

func strictFrom(dir string) (int, string) {
	root := gitRoot(dir)
	if root == "" {
		return 0, ""
	}
	data, err := readFile(filepath.Join(root, configName))
	if os.IsNotExist(err) {
		return 0, ""
	}
	var config map[string]any
	if err != nil || json.Unmarshal(data, &config) != nil || config == nil {
		reason := "invalid configuration"
		if err != nil {
			reason = osReason(err)
		}
		return 0, fmt.Sprintf("%s could not be read (%s); every record is checked in full", configName, reason)
	}
	raw := config["strictFrom"]
	if raw == nil {
		return 0, ""
	}
	n, err := strconv.Atoi(number.FindString(fmt.Sprint(raw)))
	if err != nil {
		return 0, fmt.Sprintf("%s: strictFrom=%v names no ADR number; write it as `ADR-0012` or `12`. Every record is checked in full", configName, raw)
	}
	return n, ""
}

func belowCutoff(task string, cutoff int) bool {
	if cutoff == 0 {
		return false
	}
	dir := filepath.Dir(resolved(task))
	if strings.EqualFold(filepath.Base(dir), "tasks") {
		dir = filepath.Dir(dir)
	}
	var title string
	if data, err := readFile(dir + ".md"); err == nil {
		title = adr.TitleLine(adr.TitleLineIn{Text: decode(data)}).Line
	}
	id := hooks.RecordID(filepath.Base(dir), title)
	n, err := strconv.Atoi(strings.TrimPrefix(id, "ADR-"))
	return strings.HasPrefix(id, "ADR-") && err == nil && n < cutoff
}

func (s *survey) tasks(root string) []string {
	var files []string
	// Walk the named directory even when it is a link. Never descend into
	// linked directories below it, where a cycle could grow without bound.
	stack := []string{root}
	for len(stack) > 0 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(dir)
		if err != nil {
			s.unlisted = append(s.unlisted, dir)
			continue
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			st, err := e.Info()
			if err != nil {
				if !os.IsNotExist(err) {
					s.unlisted = append(s.unlisted, path)
				}
				continue
			}
			if st.IsDir() {
				stack = append(stack, path)
				continue
			}
			if !strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				continue
			}
			st, err = os.Stat(path)
			switch {
			case os.IsNotExist(err):
			case err != nil:
				s.unread = append(s.unread, finding{path, osReason(err)})
			case st.Mode().IsRegular():
				files = append(files, path)
			case !st.IsDir():
				s.unread = append(s.unread, finding{path, "not a regular file"})
			}
		}
	}
	slices.Sort(files)
	slices.Sort(s.unlisted)
	return files
}

func claims(text, format string) []string {
	vlog, _ := section(text, verificationLog)
	seen := map[string]bool{}
	for _, line := range vlog {
		if m := claim.FindStringSubmatch(line); m != nil && !checksio.RowIsLockSnapshot(line) && shaFits(line, format) {
			seen[m[1]] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}
func runsNothing(cmd string) bool {
	for _, line := range splitlines(cmd) {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return false
		}
	}
	return true
}

func (v *run) sweep() int {
	root := v.opts["--sweep"]
	here := resolved(root)
	chain := os.Getenv(sweepEnv)
	for _, other := range filepath.SplitList(chain) {
		if other != "" && (under(other, here) || under(here, other)) {
			fmt.Fprintln(v.errOut, reentry+" — a task's Acceptance fence invoked --sweep, which would recurse without bound.")
			return 2
		}
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return v.fail("not a directory: %s", root)
	}
	if key := v.opts.first("--human", "--mutant", "--human-mutant", "--cwd", "--covers", "--steps", "--also-restore", "--restore"); key != "" {
		return v.fail("%s cannot be combined with --sweep", key)
	}
	seconds := 900
	if raw, ok := v.opts["--timeout"]; ok {
		seconds, _ = strconv.Atoi(raw)
	}
	if chain != "" {
		chain += string(os.PathListSeparator)
	}
	env := append(os.Environ(), sweepEnv+"="+chain+here)
	cutoff, note := strictFrom(root)
	shell := hooks.BashExecutable()
	var s survey
	for _, task := range s.tasks(root) {
		if err := v.ctx.Err(); err != nil {
			return v.unrun(err)
		}
		data, err := readFile(task)
		if err != nil {
			s.unread = append(s.unread, finding{task, osReason(err)})
			continue
		}
		text := decode(data)
		if !strings.Contains(text, " · exit 0 · ") {
			continue
		}
		dir := gitRoot(filepath.Dir(task))
		format := objectFormat(dir)
		if dir == "" {
			dir = filepath.Dir(task)
		}
		acc, _ := section(text, "Acceptance")
		fence := grammar.AcceptanceFence(grammar.AcceptanceFenceIn{Lines: acc})
		current := hash(grammar.NormalizeAcceptance(grammar.NormalizeAcceptanceIn{Raw: fence.Body}).Text)
		for _, digest := range claims(text, format) {
			superseded := func(why string) { s.superseded = append(s.superseded, finding{task, why}) }
			unavailable := func(why string) { s.unrunnable = append(s.unrunnable, finding{task, why}) }
			switch {
			case !fence.Found:
				superseded("the task has no Acceptance fence")
			case runsNothing(fence.Body):
				superseded("its Acceptance fence runs nothing, so it proves nothing")
			case digest != current:
				superseded("the fence has changed since")
			case shell == "":
				unavailable("no usable shell was found to run it")
			default:
				result := v.runFence(dir, fence.Body, time.Duration(seconds)*time.Second, env, nil)
				output := result.Stdout + result.Stderr
				switch {
				case result.TimedOut:
					unavailable(fmt.Sprintf("it did not finish within %ds", seconds))
				case result.Err != nil:
					unavailable("it could not be launched (" + osReason(result.Err) + ")")
				case !result.Ended:
					unavailable("its process group could not be confirmed ended")
				case result.Code == 0 && scoredNothing(output):
					s.failing = append(s.failing, finding{task, "exit 0, scored no tests"})
				case result.Code == 0:
					s.held++
				case strings.Contains(output, reentry):
					unavailable("its fence invoked the sweep; running it would recurse")
				default:
					if reason := environmentFailure(output, fence.Body); reason != "" && !someTests.MatchString(ansi.ReplaceAllString(output, "")) {
						unavailable(reason)
					} else {
						s.failing = append(s.failing, finding{task, strconv.Itoa(result.Code)})
					}
				}
			}
		}
	}
	return s.report(v, root, cutoff, note)
}

func (s *survey) report(v *run, root string, cutoff int, note string) int {
	checked := s.held + len(s.failing)
	superseded, unrunnable := len(s.superseded), len(s.unrunnable)
	demoted := map[string]bool{}
	failed, unread := []string{}, []string{}
	for _, f := range s.failing {
		failed = append(failed, f.task)
		if belowCutoff(f.task, cutoff) {
			demoted[f.task] = true
		}
	}
	for _, f := range s.unread {
		unread = append(unread, f.task)
	}
	if v.opts.has("--json") {
		enc := json.NewEncoder(v.out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(map[string]any{"claims": checked + superseded + unrunnable, "held": s.held, "false": len(failed), "superseded": superseded, "unrunnable": unrunnable, "false_claims": failed, "unlisted": append([]string{}, s.unlisted...), "unread": unread}); err != nil {
			return 1
		}
	} else {
		if note != "" {
			fmt.Fprintln(v.out, "[adr-verify] "+note)
		}
		for _, f := range s.failing {
			mark := ""
			if demoted[f.task] {
				mark = " [strictFrom]"
			}
			fmt.Fprintf(v.out, "FALSE      exit %s · %s%s\n", f.reason, f.task, mark)
		}
		for _, f := range s.superseded {
			fmt.Fprintf(v.out, "superseded %s — %s\n", f.task, f.reason)
		}
		for _, f := range s.unrunnable {
			fmt.Fprintf(v.out, "unrunnable %s — %s\n", f.task, f.reason)
		}
		for _, path := range s.unlisted {
			fmt.Fprintf(v.out, "unlisted   %s — this directory could not be listed, so the claims under it were not re-checked (UNPROVEN)\n", filepath.ToSlash(path))
		}
		for _, f := range s.unread {
			fmt.Fprintf(v.out, "unread     %s — %s, so its claims were not re-checked (UNPROVEN)\n", f.task, f.reason)
		}
		if checked == 0 {
			fmt.Fprintf(v.out, "\nNo claim in %s could be re-checked (%d superseded, %d unrunnable). There is no rate to report.\n", root, superseded, unrunnable)
		} else {
			demotion := ""
			if len(demoted) > 0 {
				demotion = fmt.Sprintf(" %d of them are below the strictFrom cutoff (ADR-%03d) and are reported as advice.", len(demoted), cutoff)
			}
			fmt.Fprintf(v.out, "\n%d/%d recorded claims no longer hold (%d superseded, %d unrunnable, neither counted).%s\n", len(failed), checked, superseded, unrunnable, demotion)
		}
	}
	if checked == 0 || len(s.unlisted) != 0 || len(s.unread) != 0 || len(demoted) < len(failed) {
		return 1
	}
	return 0
}
