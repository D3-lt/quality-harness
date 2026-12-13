package verify

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"adrlint/grammar"
	"adrlint/grammar/rows"
)

// A fresh observation of one committed claim. Never import it as a receipt
// for the original author or as evidence for another checkout.
type reproduction struct {
	Head             string `json:"head,omitempty"`
	Task             string `json:"task,omitempty"`
	TaskSHA256       string `json:"task_sha256,omitempty"`
	AcceptanceSHA256 string `json:"acceptance_sha256,omitempty"`
	RowSHA256        string `json:"row_sha256,omitempty"`
	Exit             *int   `json:"exit"`
	Outcome          string `json:"outcome"`
	Reason           string `json:"reason,omitempty"`
}

func (v *run) reproduce(raw string) int {
	var r reproduction
	finish := func(code int, reason string) int {
		r.Outcome, r.Reason = "unproven", reason
		switch code {
		case 0:
			r.Outcome = "reproduced"
		case 1:
			r.Outcome = "failed"
		}
		if err := json.NewEncoder(v.out).Encode(r); err != nil {
			fmt.Fprintln(v.errOut, "[adr-verify] could not write the reproduction report:", err)
			return 4
		}
		return code
	}
	if os.Getenv(sweepEnv) != "" {
		return finish(4, "refusing to reproduce inside another replay")
	}
	// Refuse alternate indexes, worktrees, objects and command-line Git config.
	// Ask this Git which variables affect the repository it sees.
	keys, ok := git(".", "rev-parse", "--local-env-vars")
	if !ok || keys == "" {
		return finish(4, "could not check the Git environment")
	}
	for _, key := range strings.Fields(keys) {
		if _, set := os.LookupEnv(key); set {
			return finish(4, "unset "+key+" before reproducing a claim")
		}
	}
	root := gitSays(".", "--no-replace-objects", "rev-parse", "--show-toplevel")
	if root == "" || pathKey(".") != pathKey(root) {
		return finish(4, "run from the root of a clean Git checkout")
	}
	path := portable(raw)
	if looksAbsolute(path) || !filepath.IsLocal(path) || strings.Contains("/"+path+"/", "/../") || !utf8.ValidString(path) {
		return finish(4, "name one repository-relative task path")
	}
	r.Task = filepath.ToSlash(filepath.Clean(path))
	r.Head = gitSays(root, "--no-replace-objects", "rev-parse", "--verify", "HEAD^{commit}")
	if len(r.Head) != 40 && len(r.Head) != 64 {
		return finish(4, "could not read HEAD")
	}
	// The object name takes a literal path, never a user-controlled pathspec.
	blob, ok := git(root, "--no-replace-objects", "cat-file", "blob", r.Head+":"+r.Task)
	if !ok || !utf8.ValidString(blob) {
		return finish(4, "the task must be a readable UTF-8 file committed at HEAD")
	}
	r.TaskSHA256 = hash(blob)
	text := normalize(blob)
	if reason := r.checkoutProblem(root, text); reason != "" {
		return finish(4, reason)
	}
	if _, err := inspect(root, configName); err != nil {
		return finish(4, "cannot safely read the fence timeout configuration")
	}
	task := run{name: filepath.Base(r.Task), out: io.Discard, text: reproductionView(text)}
	if task.validateTask() != 0 {
		return finish(4, "the committed task is malformed")
	}
	lines, _ := section(task.text, "Acceptance")
	cmd := command(lines)
	if runsNothing(cmd) {
		return finish(4, "no runnable Acceptance fence")
	}
	r.AcceptanceSHA256 = hash(cmd)
	log, _ := section(task.text, verificationLog)
	format := "sha1"
	if len(r.Head) == 64 {
		format = "sha256"
	}
	for _, line := range grammar.UnfencedLines(grammar.UnfencedIn{Lines: log}).Lines {
		row := rows.MatchRow(rows.MatchIn{Kind: rows.VlogDigest, Line: line})
		// A lock refresh is never an Acceptance run, even if a damaged
		// snapshot lost its hash or kind during a merge.
		if row.Groups["exit"] == "0" && row.Groups["digest"] == r.AcceptanceSHA256 &&
			row.Groups["test_lock_kind"] == "" && row.Groups["command"] != relockCommand &&
			row.Groups["command"] != replaceLockCommand && shaFits(line, format) &&
			!rows.RowDateProblem(rows.DateProblemIn{Line: line}).Found {
			r.RowSHA256 = hash(line)
		}
	}
	if r.RowSHA256 == "" {
		return finish(4, "no committed exit-0 row for the current Acceptance fence")
	}
	p := v.runFence(root, cmd, v.fenceTimeout(), append(os.Environ(), sweepEnv+"="+root), nil)
	if p.Code >= 0 {
		r.Exit = &p.Code
	}
	switch {
	case p.TimedOut:
		return finish(4, "the Acceptance fence timed out")
	case p.Left || !p.Ended || p.WaitPending:
		return finish(4, "the Acceptance process tree did not finish cleanly")
	case p.Err != nil || p.Code < 0:
		return finish(4, "the Acceptance fence could not start or was interrupted")
	}
	if reason := r.checkoutProblem(root, text); reason != "" {
		return finish(4, reason)
	}
	if v.ctx.Err() != nil {
		return finish(4, "reproduction interrupted")
	}
	output := p.Stdout + "\n" + p.Stderr
	if p.Code != 0 {
		if environmentFailure(output, cmd) != "" && !someTests.MatchString(ansi.ReplaceAllString(output, "")) {
			return finish(4, "the Acceptance environment was unavailable")
		}
		return finish(1, "the Acceptance fence exited nonzero")
	}
	if scoredNothing(output) {
		return finish(1, "the Acceptance fence scored no tests")
	}
	return finish(0, "")
}

// A comment can start before a heading and enclose entire fenced examples.
// Keep commands and rows intact. Splicing around a comment could create
// a heading, command or claim that was never present in the committed task.
func reproductionView(text string) string {
	lines := splitlines(text)
	header := grammar.FrontmatterClose(grammar.FrontmatterCloseIn{Lines: lines})
	var fence grammar.FenceOpenedOut
	opener, inner := 0, 0
	comment := false
	for i, line := range lines {
		if header.Found && i <= header.Index {
			lines[i] = ""
			continue
		}
		indented := grammar.IndentedCode(grammar.IndentedCodeIn{Line: line}).Indented
		if fence.Opened {
			if !grammar.FenceCloses(grammar.FenceClosesIn{Line: line, Marker: fence.Marker, Length: fence.Length}).Closes {
				continue
			}
			if indented {
				inner = max(inner, len(strings.Trim(line, " \t")))
				continue
			}
			if inner > 0 {
				// The legacy grammar accepts closers at any indentation.
				// Widen only the surrounding delimiters in this view so it
				// reads the original body (including heredocs) byte for byte.
				marker := strings.Repeat(string(fence.Marker), inner+1)
				lines[opener] = strings.Replace(lines[opener], marker[:fence.Length], marker, 1)
				lines[i] = marker
			}
			fence.Opened = false
			continue
		}
		if !comment && indented {
			lines[i] = ""
			continue
		}
		if comment {
			lines[i] = ""
		} else {
			fence = grammar.FenceOpened(grammar.FenceOpenedIn{Line: line})
			if fence.Opened {
				opener, inner = i, 0
				continue
			}
		}
		comment = grammar.WithoutMarkdownComments(grammar.HTMLCommentIn{Line: line, Active: comment}).Active
	}
	if fence.Opened {
		// Leave an unmatched opener for validation, even if an indented
		// marker inside it would otherwise be taken as the closer.
		lines = lines[:opener+1]
	}
	return strings.Join(lines, "\n")
}

// Status can hide assume-unchanged and skip-worktree entries. Require the
// normal cached tag and check the task itself, allowing checkout line endings.
func (r reproduction) checkoutProblem(root, text string) string {
	path, err := inspect(root, filepath.FromSlash(r.Task))
	if err != nil {
		return "task must be a regular file without links"
	}
	data, err := readFile(path)
	if err != nil || normalize(string(data)) != text {
		return "task is unreadable or differs from HEAD"
	}
	entries, warning, ok := observeGit(root, "ls-files", "-v", "--stage", "-z")
	if !ok || warning != "" {
		return "could not inspect the checkout index"
	}
	regular := false
	for entry := range strings.SplitSeq(entries, "\x00") {
		if entry == "" {
			continue
		}
		if !strings.HasPrefix(entry, "H ") {
			return "checkout uses hidden or sparse index entries"
		}
		if meta, name, _ := strings.Cut(entry, "\t"); name == r.Task {
			regular = strings.HasPrefix(meta, "H 100")
		}
	}
	if !regular {
		return "task is not a regular file in the index"
	}
	// Git can exit zero while warning about unreadable directories.
	status, warning, ok := observeGit(root, "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
		"status", "--porcelain=v1", "-z", "--untracked-files=normal", "--ignore-submodules=none")
	if !ok || warning != "" || status != "" {
		return "checkout is dirty or could not be read completely"
	}
	if gitSays(root, "--no-replace-objects", "rev-parse", "--verify", "HEAD^{commit}") != r.Head {
		return "HEAD changed or could not be read"
	}
	return ""
}
