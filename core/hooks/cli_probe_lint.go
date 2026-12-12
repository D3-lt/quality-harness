package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type probeCandidate struct {
	file, reason      string
	tasks             []string
	frozen, undecided bool
}

func (c probeCandidate) taskDir() string {
	if len(c.tasks) == 0 {
		return ""
	}
	return filepath.Dir(c.tasks[0])
}

func (c probeCandidate) batchable() bool {
	if c.reason != "" || strings.TrimSpace(c.file) != c.file || strings.ContainsAny(c.file, "\r\n") {
		return false
	}
	dir := c.taskDir()
	return dir == "" || dir == filepath.Join(filepath.Dir(c.file), "tasks") || dir == filepath.Join(strings.TrimSuffix(c.file, filepath.Ext(c.file)), "tasks")
}

// Batch answers must match the requested list in order. Never use a partial
// set if the process failed or a header is missing; retry one record at a time.
func probeParseBatch(text string, names []string) map[string]ProcessResult {
	out := map[string]ProcessResult{}
	for i, name := range names {
		header, body, ok := strings.Cut(text, "\n")
		if !ok {
			return nil
		}
		raw, ok := strings.CutPrefix(header, "==> "+name+" exit=")
		if !ok {
			return nil
		}
		code, err := strconv.ParseUint(raw, 10, 31)
		if err != nil {
			return nil
		}
		text = ""
		if i+1 < len(names) {
			next := "==> " + names[i+1] + " exit="
			boundary := 0
			if !strings.HasPrefix(body, next) {
				boundary = strings.Index(body, "\n"+next) + 1
				if boundary == 0 {
					return nil
				}
			}
			text, body = body[boundary:], body[:boundary]
		}
		out[name] = ProcessResult{Stdout: body, Code: int(code), Ended: true}
	}
	return out
}

func (p *corpusProbe) batch(records []probeCandidate) (map[string]ProcessResult, probeMap) {
	var files []string
	for _, c := range records {
		if c.batchable() {
			files = append(files, c.file)
		}
	}
	files = dcOrdered(files)
	entries := map[string]ProcessResult{}
	var ms int64
	if len(files) > 0 {
		list := filepath.Join(p.scratch, "list")
		start := time.Now()
		entries = nil
		if os.WriteFile(list, []byte(strings.Join(files, "\n")+"\n"), 0600) == nil {
			result, why, _ := p.run(p.timeout, nil, "adr-lint", "--batch", list)
			if why == "" {
				entries = probeParseBatch(result.Stdout, files)
			}
		}
		ms = time.Since(start).Round(time.Millisecond).Milliseconds()
	}
	if entries == nil {
		source := probeMap{"mode": "per-record"}
		if ms > 0 {
			source["batchRefusedMs"] = ms
			p.timed("adr-lint", "(batch refused)", ms)
		}
		return nil, source
	}
	if len(files) > 0 {
		p.timed("adr-lint", "(batch)", ms)
	}
	return entries, probeMap{"mode": "batch", "records": len(entries), "ms": ms}
}

var probeLintHeader = regexp.MustCompile(`^\[(PASS|FAIL|UNPROVEN)\] |not-recognised|NOT A DECISION RECORD`)
var probeLintFinding = regexp.MustCompile(`^  \S`)

func (p *corpusProbe) lintResult(file string, run ProcessResult) probeMap {
	verdict := fmt.Sprintf("exit %d", run.Code)
	reason := ""
	all := run.Stdout + run.Stderr
	if run.Code == 2 && !strings.Contains(all, "not-recognised") && !strings.Contains(all, "NOT A DECISION RECORD") {
		why := probeFirst(run.Stderr)
		if why == "" {
			why = "exit 2"
		}
		p.note("adr-lint "+file, why)
	}
	for _, line := range strings.Split(all, "\n") {
		match := probeLintHeader.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		switch {
		case match[1] != "":
			verdict = match[1]
		case match[0] == "not-recognised":
			verdict = "not-recognised"
			if at := strings.Index(line, "This file: "); at >= 0 {
				reason = line[at:]
			}
		default:
			verdict = "not-a-record"
		}
		break
	}
	advice, unproven := []any{}, []any{}
	for _, line := range strings.Split(run.Stdout, "\n") {
		if strings.HasPrefix(line, "  advice: ") || strings.HasPrefix(line, "  advice withheld: ") {
			advice = append(advice, p.scrub(strings.TrimSpace(line)))
		}
		if strings.HasPrefix(line, "  unproven: ") {
			unproven = append(unproven, p.scrub(strings.TrimSpace(line)))
			if verdict == "UNPROVEN" && reason == "" {
				reason = line
			}
		}
		if verdict == "FAIL" && probeLintFinding.MatchString(line) && !strings.HasPrefix(line, "  advice:") && (reason == "" || strings.Contains(line, "holds NUL bytes") && !strings.Contains(reason, "holds NUL bytes")) {
			reason = line
		}
	}
	if strings.HasPrefix(verdict, "exit ") {
		reason = probeFirst(run.Stderr)
		if reason == "" {
			reason = probeFirst(run.Stdout)
		}
	}
	row := probeMap{"file": file, "exit": run.Code, "verdict": verdict}
	if reason != "" {
		row["reason"] = p.scrub(strings.TrimSpace(reason))
	}
	if verdict == "PASS" || verdict == "FAIL" {
		row["advice"] = advice
	}
	if len(unproven) > 0 {
		row["unproven"] = unproven
	}
	return row
}

func (p *corpusProbe) lint(candidates []probeCandidate) ([]any, probeMap) {
	batch, source := p.batch(candidates)
	out := []any{}
	for _, c := range candidates {
		file := p.normal(c.file)
		row := probeMap{"file": file, "exit": nil, "verdict": nil}
		if c.reason != "" {
			row["verdict"], row["reason"] = "unread", p.scrub(c.reason)
		} else {
			result, ok := batch[c.file]
			why := ""
			if !ok {
				args := []string{"adr-lint", c.file}
				if dir := c.taskDir(); dir != "" {
					args = append(args, dir)
				}
				var ms int64
				result, why, ms = p.run(p.timeout, nil, args...)
				p.timed("adr-lint", file, ms)
			}
			if why != "" {
				p.note("adr-lint "+file, why)
			} else {
				row = p.lintResult(file, result)
			}
		}
		if c.frozen {
			row["frozen"] = true
		}
		if c.undecided {
			row["undecided"] = true
		}
		out = append(out, row)
	}
	return out, source
}
