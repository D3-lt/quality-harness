package hooks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const reviewBudget = 10 * time.Minute

func resolveReviewer(host string) string {
	switch host {
	case "codex":
		for _, bin := range []string{jsTrim(os.Getenv("CODEX_CLI_PATH")), "/Applications/ChatGPT.app/Contents/Resources/codex"} {
			if bin != "" && exists(bin) {
				return bin
			}
		}
	case "cursor":
		host = "agent"
	}
	path, err := exec.LookPath(host)
	if err != nil {
		return ""
	}
	return path
}

const reviewCriteria = `A finding blocks only when all are true:
1. It is inside stated scope or a regression caused by the diff.
2. It is material to correctness, security, data integrity, required behavior, or concrete
   maintainability.
3. It cites exact code plus a failing check, reproduction, violated contract, or direct trace.
4. It has a minimal in-scope remedy.
5. It explains why existing passing evidence does not already settle the concern.
Style preferences, future-proofing, alternative architectures, speculative edge cases, raw
duplication, and optional cleanup are advisory.`

func (q reviewRequest) prompt() string {
	if q.requirements == "" {
		q.requirements = "use repository-owned acceptance criteria"
	}
	if q.evidence == "" {
		q.evidence = "none supplied"
	}
	return strings.Join([]string{
		"You are an assigned read-only leaf reviewer. Do not edit, stage, commit, push, or start another review session.",
		"Repository: " + stringify(q.repo) + ". Scope: " + stringify(q.scope) + ".",
		"Inspect exactly that scope, read-only: for \"uncommitted\", `git status --short`, `git diff HEAD` and every untracked path; for \"commit <sha>\", `git show <sha>`; for \"base <ref>\", `git diff <ref>...HEAD`.",
		"Requirements: " + stringify(q.requirements) + ".",
		"Caller-observed evidence (immutable): " + q.evidence + ".",
		"Check what success promises the caller against an in-scope case the supplied evidence leaves open. Report independent findings together and identify checks a blocker prevented. On a fix review, verify prior findings, deferred checks, and behavior affected by the repair.",
		"For input or recovery risks, compare a baseline with a relevant perturbation. If conditions interact or scale matters, inspect a bounded combined or extreme fixture and its observed outcome.",
		reviewCriteria,
		"Reply with one JSON object {status, findings, model} and nothing else. status is clean, blocking, evidence-limited, or unavailable.",
		"Each finding is {file, line, problem, impact, evidence, minimal_fix, severity}, severity blocking or advisory.",
	}, "\n")
}

func clearReviewDir(dir string) {
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintf(os.Stderr, "host-review: the temporary directory %s was not removed (%s)\n", dir, errCode(err, err.Error()))
	}
}

var reviewTokenCount = regexp.MustCompile(`^(?:tokens used|[\d,]+)$`)

func reviewProblem(host string, child ProcessResult) string {
	if child.TimedOut {
		return host + " was killed at its budget of 600 s"
	}
	if child.Signal != "" {
		return host + " was stopped by " + child.Signal + " before it finished"
	}
	if child.Err != nil {
		return child.Err.Error()
	}
	if child.Code == 0 {
		return ""
	}
	output := child.Stderr
	if host != "codex" {
		output += "\n" + child.Stdout
	}
	said := ""
	for line := range strings.SplitSeq(output, "\n") {
		line = jsTrim(line)
		if line != "" && !(host == "codex" && reviewTokenCount.MatchString(line)) {
			said = line
		}
	}
	if said != "" {
		runes := []rune(said)
		said = ": " + string(runes[:min(300, len(runes))])
	}
	return fmt.Sprintf("%s exited %d%s", host, child.Code, said)
}

func (l reviewLauncher) codex(q reviewRequest, bin, prompt string, skipRepoCheck bool) (string, string) {
	dir, err := os.MkdirTemp("", "qh-codex-")
	if err != nil {
		return "", "a temporary directory for its final message could not be made (" + errCode(err, err.Error()) + ")"
	}
	defer clearReviewDir(dir)
	output := filepath.Join(dir, "last-message.txt")
	args := []string{"exec"}
	help := l.run(Process{Name: bin, Args: []string{"exec", "--help"}, Timeout: 30 * time.Second})
	if help.Err == nil && help.Code == 0 && strings.Contains(help.Stdout, "--ignore-user-config") {
		args = append(args, "--ignore-user-config")
	}
	args = append(args, "-C", q.repo, "-s", "read-only", "-m", q.model, "-c", `model_reasoning_effort="`+q.effort+`"`,
		"-c", `sandbox_mode="read-only"`, "--ephemeral")
	if skipRepoCheck {
		args = append(args, "--skip-git-repo-check")
	}
	args = append(args, "-o", output, prompt)
	child := l.run(Process{Name: bin, Args: args, Timeout: reviewBudget})
	if reason := reviewProblem("codex", child); reason != "" {
		return "", reason
	}
	text, _ := os.ReadFile(output)
	if jsTrim(string(text)) == "" {
		return child.Stdout, ""
	}
	return string(text), ""
}

func (l reviewLauncher) cursor(q reviewRequest, bin string) *Obj {
	args := []string{"-p", "--output-format", "json", "--mode", "ask", "--sandbox", "enabled", "--trust"}
	if model := jsTrim(q.model); model != "" {
		args = append(args, "--model", model)
	}
	child := l.run(Process{Name: bin, Args: append(args, q.prompt()), Dir: q.repo, Timeout: reviewBudget})
	if reason := reviewProblem("agent", child); reason != "" {
		return q.unavailable(reason)
	}
	return q.parse(child.Stdout)
}

func (q reviewRequest) scopeDiff(r reviewRange) (string, bool) {
	var commands [][]string
	switch kind := argAt(strings.Fields(q.scope), 0); {
	case kind == "base" && r.base != "" && r.head != "":
		commands = [][]string{{"log", "--oneline", r.base + ".." + r.head}, {"diff", r.base + "..." + r.head}}
	case kind == "commit" && r.head != "":
		commands = [][]string{{"show", r.head}}
	case kind == "uncommitted":
		commands = [][]string{{"status", "--short"}, {"diff", "HEAD"}}
	default:
		return "", false
	}
	var parts []string
	for _, args := range commands {
		r := git(time.Minute, nil, append([]string{"-C", q.repo}, args...)...)
		if r.err != nil || r.status != 0 || len(r.stdout) > 256<<20 {
			return "", false
		}
		parts = append(parts, r.stdout)
	}
	return strings.Join(parts, "\n"), true
}

func (l reviewLauncher) claude(q reviewRequest, bin string, r reviewRange) *Obj {
	diff, ok := q.scopeDiff(r)
	if !ok {
		return q.unavailable("the diff of scope " + stringify(q.scope) + " could not be made")
	}
	dir, err := os.MkdirTemp("", "qh-claude-review-")
	if err != nil {
		return q.unavailable("a directory for the scope's diff could not be made (" + errCode(err, err.Error()) + ")")
	}
	defer clearReviewDir(dir)
	file := filepath.Join(dir, "scope.diff")
	if err := os.WriteFile(file, []byte(diff), 0600); err != nil {
		return q.unavailable("the scope's diff could not be written (" + errCode(err, err.Error()) + ")")
	}
	prompt := q.prompt() + "\nYou have no shell. The launcher wrote that scope's commits and diff to " + stringify(file) + ": read it there, and read any file of the repository you need."
	args := []string{"-p", "--output-format", "json", "--safe-mode", "--no-session-persistence", "--strict-mcp-config",
		"--permission-mode", "dontAsk", "--permission-prompts", "none", "--tools", "Read,Grep,Glob", "--add-dir", dir,
		"--model", q.model, prompt}
	child := l.run(Process{Name: bin, Args: args, Dir: q.repo, Timeout: reviewBudget})
	if reason := reviewProblem("claude", child); reason != "" {
		return q.unavailable(reason)
	}
	envelope, err := parseJSON(child.Stdout)
	result, ok := get(envelope, "result").(string)
	if err != nil || !isFalse(get(envelope, "is_error")) || !ok {
		reason := "claude did not finish a review"
		if subtype := get(envelope, "subtype"); truthy(subtype) {
			reason += " (" + jsString(subtype) + ")"
		}
		return q.unavailable(reason)
	}
	text := jsTrim(result)
	if strings.HasPrefix(text, "```") {
		text = strings.TrimPrefix(text[3:], "json")
	}
	return q.parse(jsTrim(strings.TrimSuffix(text, "```")))
}
