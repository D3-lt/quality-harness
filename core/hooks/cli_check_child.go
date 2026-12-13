package hooks

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Both output streams are copied concurrently. The classifier needs only the
// last 64 KiB, but the removal check counts tests across the entire stream.
type checkTail struct {
	mu      sync.Mutex
	data    bytes.Buffer
	cut     bool
	counter checkCounter
}

func (t *checkTail) Write(p []byte) (int, error) {
	const kept = 256 << 10
	t.mu.Lock()
	defer t.mu.Unlock()
	t.counter.feed(string(p))
	n := len(p)
	if n+t.data.Len() > kept {
		t.cut = true
		if n >= kept {
			t.data.Reset()
			p = p[n-kept:]
		} else {
			t.data.Next(n + t.data.Len() - kept)
		}
	}
	t.data.Write(p)
	return n, nil
}

func (t *checkTail) verdictText() string {
	raw := t.data.Bytes()
	return string(raw[max(0, len(raw)-(64<<10)):])
}

func (t *checkTail) output() string {
	s := strings.ToValidUTF8(t.data.String(), "\uFFFD")
	if t.cut {
		_, s, _ = strings.Cut(s, "\n")
	}
	last := ""
	if strings.HasSuffix(s, "\n") {
		last = "\n"
		s = strings.TrimSuffix(s, "\n")
	}
	lines := strings.Split(s, "\n")
	return strings.Join(lines[max(0, len(lines)-400):], "\n") + last
}

func (c checkRunner) runProjectCheck(tail *checkTail, turn checkTurn) ProcessResult {
	shell := "/bin/sh"
	if runtime.GOOS == "windows" {
		shell = BashExecutable()
		if shell == "" {
			return ProcessResult{Code: -1, Ended: true, Err: errors.New("no bash was found; install Git for Windows or set CLAUDE_CODE_GIT_BASH_PATH, because cmd.exe cannot run a POSIX check")}
		}
	}
	out, timeout := os.Stdout, checkTimeout()
	if c.landing != nil {
		out, timeout = os.Stderr, checkSeconds("QUALITY_HARNESS_CHECK_TIMEOUT", 1800)
	}
	// Keep stdin available for git commit -F -. The project's command sees EOF.
	return c.runCheckChild(Process{Name: shell, Args: []string{"-c", c.command}, Dir: c.root,
		Stdout: io.MultiWriter(tail, out), Stderr: io.MultiWriter(tail, os.Stderr),
		Timeout: timeout,
		// A killed wrapper can leave the whole child group alive. Publish its
		// PID before allowing it to start, so other checks can see the group.
		OnStart: func(pid int) error { turn.mark("running", pid); return nil },
	})
}

// Both the check and git commit run in owned process groups. Forward the
// caller’s interruption even after the check has finished.
func (c checkRunner) runCheckChild(p Process) ProcessResult {
	p.Interrupt, p.Grace = c.stop, time.Second
	return RunBounded(p)
}

func classifyCheck(r ProcessResult, text, command string) (exit, interrupt any, verdict string) {
	switch {
	case r.Interrupt == os.Interrupt:
		interrupt = "SIGINT"
	case r.Interrupt != nil || r.TimedOut:
		interrupt = "SIGTERM"
	case r.WaitPending || r.Err == errTreeUnconfirmed:
		return nil, nil, "unproven"
	case r.Err != nil:
		return nil, nil, "unstarted"
	case r.Signal != "":
		interrupt = r.Signal
	}
	if r.Code >= 0 {
		exit = float64(r.Code)
	}
	if interrupt != nil {
		return exit, interrupt, "interrupted"
	}
	if r.Code == 0 && (r.Left || r.PID > 0 && !r.Ended) {
		return exit, nil, "unproven"
	}
	return exit, nil, checkVerdict(r.Code, text, command)
}

var (
	checkRunning     = regexp.MustCompile(`(?i)\b(?:command|process)\s+(?:is\s+)?(?:still\s+)?running\b|\brunning in background\b|\bbackground (?:task|process|command)(?:\s+with)?\s+ID\b`)
	checkCouldNotRun = regexp.MustCompile(`(?i)command not found|no such file or directory|permission denied|executable file not found|ENOENT|EACCES|is not recognized as an internal or external command|is not recognized as the name of a cmdlet|CommandNotFoundException|the system cannot find the (?:file|path) specified|access is denied|cannot connect to the docker daemon|is the docker daemon running|could not open input file|timed out|timeout exceeded|deadline exceeded|ETIMEDOUT|killed by signal|SIGKILL|SIGTERM|terminated by taskkill`)
	checkZero        = regexp.MustCompile(`(?i)\b(?:no tests? (?:found|ran|collected|matched|to run)|ran 0 tests?|running 0 tests?|collected 0 items|0 tests? (?:run|executed|collected|passed)|0 passing|tests\s+0|no test files)\b`)
	cargoTestCmd     = regexp.MustCompile(`(?i)\bcargo\s+test\b`)
	cargoRun         = regexp.MustCompile(`(?i)\brunning\s+(\d+)\s+tests?\b`)
	cargoPass        = regexp.MustCompile(`(?i)\btest result:\s+ok\.\s+(\d+)\s+passed\b`)
	cargoNonzero     = regexp.MustCompile(`(?m)^test result: ok\. [1-9]\d* passed; \d+ failed\b`)
	goTestCmd        = regexp.MustCompile(`(?i)\bgo\s+test\b`)
	goCheckOutput    = regexp.MustCompile(`"Output":"(ok\s(?:[^"\\]|\\.)*\\n)"`)
	goCheckedPackage = regexp.MustCompile(`^ok\s+\S+\s+(?:\d+(?:\.\d+)?s|\(cached\))(?:\s|$)`)
)

// Node's test count includes skipped and todo tests. Only a summary with
// both scores observed as zero proves no work. Another package may have
// scored tests in the same report. Accept both TAP and spec reporters.
var (
	nodeNoScore = regexp.MustCompile(`(?m)^[#ℹ] tests [0-9]+\r?\n(?:[#ℹ] suites [0-9]+\r?\n)?[#ℹ] pass 0\r?\n[#ℹ] fail 0\r?\n(?:[#ℹ] cancelled [0-9]+\r?\n)?[#ℹ] skipped [0-9]+\r?$`)
	// A diagnostic from a test can itself be "# pass 1". Require a complete
	// sequence of Node counters before treating it as another package's score.
	nodeScore = regexp.MustCompile(`(?m)^[#ℹ] tests [1-9]\d*\r?\n[#ℹ] suites \d+\r?\n` +
		`(?:[#ℹ] pass [1-9]\d*\r?\n[#ℹ] fail \d+|[#ℹ] pass 0\r?\n[#ℹ] fail [1-9]\d*)\r?\n` +
		`[#ℹ] cancelled \d+\r?\n[#ℹ] skipped \d+\r?\n[#ℹ] todo \d+\r?$`)
	// A spec title can span several lines. A bare "1 passed" is not
	// a summary. Match Vitest's files and tests together, and pytest's
	// count with its run duration.
	vitestScore = regexp.MustCompile(`(?m)^[ \t]*Test Files[ \t]+[^\r\n]*\(\d+\)[ \t]*\r?\n` +
		`[ \t]*Tests[ \t]+(?:\d+ [a-z]+ \| )*[1-9]\d* (?:passed|failed)(?: \| \d+ [a-z]+)* \(\d+\)[ \t]*\r?$`)
	mixedScore = regexp.MustCompile(`(?m)^(?:--- (?:PASS|FAIL): \S+ \([\d.]+s\)|(?:ok|PASS|FAIL)[ \t]+\S+[ \t]+(?:[\d.]+s|\(cached\))|` +
		`(?:=+[ \t]*)?(?:[0-9]+ [a-z]+, )*[1-9]\d* (?:passed|failed)(?:, [0-9]+ [a-z]+)* in [\d.]+s(?: +=+)?|` +
		`[ \t]*[1-9]\d* (?:passing|failing) \([\d.]+m?s\)|test result: (?:ok|FAILED)\. [1-9]\d* passed; \d+ failed.*|` +
		`OK \([1-9]\d* tests?, \d+ assertions?\)|Tests:[ \t]+(?:\d+ (?:skipped|todo), )*[1-9]\d* (?:passed|failed), (?:\d+ [a-z]+, )*\d+ total|[1-9]\d* (?:examples?|tests?), \d+ failures?.*)[ \t]*\r?$`)
)

// NodeTestScores distinguishes an empty Node summary from a mixed report
// that also contains a positive count from Node or a different runner.
func NodeTestScores(text string) (empty, scored bool) {
	if !strings.Contains(text, "pass ") && !strings.Contains(text, "fail ") {
		return false, false
	}
	if strings.Contains(text, "\x1b") {
		text = checkANSI.ReplaceAllString(text, "")
	}
	empty = nodeNoScore.MatchString(text)
	return empty, nodeScore.MatchString(text) || empty && (vitestScore.MatchString(text) || mixedScore.MatchString(text))
}

// A suite may include packages without tests. A passing package in the same
// report rules out an inference that the whole suite did no work.
func checkRanNoTests(text, command string) bool {
	if cargoTestCmd.MatchString(command) {
		for _, re := range []*regexp.Regexp{cargoRun, cargoPass} {
			matches := re.FindAllStringSubmatch(text, -1)
			if len(matches) == 0 {
				continue
			}
			for _, m := range matches {
				if strings.Trim(m[1], "0") != "" {
					return false
				}
			}
			return true
		}
	}
	empty, scored := NodeTestScores(text)
	if scored || !empty && !checkZero.MatchString(text) || cargoNonzero.MatchString(text) {
		return false
	}
	goCmd := goTestCmd.MatchString(command)
	for line := range strings.SplitSeq(text, "\n") {
		if goCmd && strings.HasPrefix(line, "{") {
			if strings.Contains(line, `"Action":"pass"`) && strings.Contains(line, `"Test":"`) {
				return false
			}
			if m := goCheckOutput.FindString(line); m != "" && !strings.Contains(m, "[no tests to run]") {
				return false
			}
		}
		if goCheckedPackage.MatchString(line) && !strings.Contains(line, "[no tests to run]") {
			return false
		}
	}
	return true
}

func checkVerdict(code int, text, command string) string {
	if checkRunning.MatchString(text) {
		return "running"
	}
	switch code {
	case 0:
		if checkRanNoTests(text, command) {
			return "no-work"
		}
		return "passed"
	case 126, 127, 9009:
		return "unstarted"
	case 124:
		return "timeout"
	}
	lines := 0
	for line := range strings.SplitSeq(text, "\n") {
		if jsTrim(line) != "" {
			lines++
		}
	}
	if lines <= 8 && checkCouldNotRun.MatchString(text) {
		return "unproven"
	}
	return "failed"
}
