package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	reviewCodexModel  = "gpt-6.2-sol"
	reviewClaudeModel = "claude-opus-5-5"
	reviewBadModel    = "QUALITY_HARNESS_CODEX_MODEL is not a model name: letters, digits, dots, dashes and underscores, starting with a letter or a digit"
	reviewBadEffort   = "effort is not one of high, xhigh, max, ultra"
	reviewHelp        = `Usage: host-review --host <codex|cursor|claude|pi> --repo <dir> --scope <scope>
                   [--requirements <text>] [--evidence <text>] [--model <name>]
                   [--effort <high|xhigh|max|ultra>]
       host-review --host codex --repo <dir> --prompt-file <file>
                   [--range <base>..<head>] [--effort <level>] [--skip-git-repo-check]

Scope is "uncommitted", "commit <sha>" or "base <ref>". A structured review
prints JSON. The prompt-file form prints the final message unchanged and
records the last VERDICT line. Both forms record reviews in reviews.jsonl
for the clone. The launcher reports unavailable hosts with exit 2.
Codex uses QUALITY_HARNESS_CODEX_MODEL when set and otherwise ` + reviewCodexModel + "."
)

var (
	reviewModelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	reviewTwoRefs   = regexp.MustCompile(`^(\S+?)\.\.(\S+)$`)
	reviewVerdict   = regexp.MustCompile(`^VERDICT:\s*(APPROVE|REQUEST CHANGES|EVIDENCE-LIMITED)(?:\s+—\s+.*)?\s*$`)
)

type reviewRequest struct {
	host, model, effort                 string
	repo, scope, requirements, evidence string
}

type reviewRange struct {
	base, head string
	exact      bool
}

type reviewLauncher struct {
	resolve func(string) string
	run     func(Process) ProcessResult
}

func reviewArg(args []string, name, fallback string) string {
	if i := slices.Index(args, name); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return fallback
}

func reviewOptional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// RunHostReviewCLI launches a read-only reviewer, then records exactly the
// range resolved before launch, even if HEAD moved during the review.
func RunHostReviewCLI(args []string) int {
	return (reviewLauncher{resolve: resolveReviewer, run: RunBounded}).cli(args)
}

func (l reviewLauncher) cli(args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Println(reviewHelp)
		return 0
	}
	arg := func(name string) string { return reviewArg(args, "--"+name, "") }
	q := reviewRequest{host: arg("host"), repo: arg("repo"), scope: arg("scope"), requirements: arg("requirements"), evidence: arg("evidence")}
	switch q.host {
	case "codex":
		q.effort = reviewArg(args, "--effort", "high")
		q.model = reviewCodexModel
		if named, ok := os.LookupEnv("QUALITY_HARNESS_CODEX_MODEL"); ok {
			if reviewModelName.MatchString(named) {
				q.model = named
			} else {
				q.model = ""
			}
		}
	case "cursor":
		q.model = arg("model")
	case "claude":
		q.model = reviewArg(args, "--model", reviewClaudeModel)
	}
	if slices.Contains(args, "--prompt-file") {
		return l.promptFile(q, args)
	}
	result := l.review(q)
	fmt.Println(stringify(result))
	if strict(result.Get("status"), "unavailable") {
		return 2
	}
	return 0
}

func (q reviewRequest) unavailable(reason string) *Obj {
	return O("status", "unavailable", "host", reviewOptional(q.host), "model", reviewOptional(q.model),
		"effort", reviewOptional(q.effort), "bound", "unproven", "findings", []any{}, "reason", reason)
}

func validReview(parsed any) bool {
	status := strOr(get(parsed, "status"))
	findings, ok := get(parsed, "findings").([]any)
	if !ok || (!bsReviewCovering[status] && status != "unavailable") {
		return false
	}
	blocking := false
	for _, f := range findings {
		for _, key := range []string{"file", "problem", "impact", "evidence", "minimal_fix"} {
			if _, ok := get(f, key).(string); !ok {
				return false
			}
		}
		switch strOr(get(f, "severity")) {
		case "blocking":
			blocking = true
		case "advisory":
		default:
			return false
		}
	}
	if status == "blocking" {
		return blocking
	}
	return status != "clean" || !blocking
}

func (q reviewRequest) parse(text string) *Obj {
	source := jsTrim(text)
	parsed, err := parseJSON(source)
	if err != nil {
		start, end := strings.LastIndexByte(source, '{'), strings.LastIndexByte(source, '}')
		if start >= 0 && end > start {
			parsed, _ = parseJSON(source[start : end+1])
		}
	}
	if !validReview(parsed) {
		return q.unavailable("the host did not return the review schema")
	}
	status := strOr(get(parsed, "status"))
	printed := jsTrim(strOr(get(parsed, "model")))
	pin := jsTrim(q.model)
	disagrees := pin != "" && printed != "" && printed != pin
	bound := "pinned"
	if pin == "" || status == "unavailable" {
		bound = "unproven"
	} else if disagrees {
		bound = "disagrees"
	}
	if pin == "" {
		pin = printed
	}
	row := O("status", status, "host", q.host, "model", reviewOptional(pin), "effort", reviewOptional(q.effort), "bound", bound)
	if disagrees {
		row.Set("reportedModel", printed)
	}
	reason := strOr(get(parsed, "reason"))
	if reason == "" && status == "unavailable" {
		reason = "the reviewer answered that it was unavailable"
	}
	return row.Set("findings", get(parsed, "findings")).Set("reason", reason)
}

func reviewSHA(repo, ref string) string {
	if ref == "" {
		return ""
	}
	r := git(10*time.Second, nil, "-C", repo, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	id := strings.TrimSpace(r.stdout)
	if r.err != nil || r.status != 0 || !bsFullSha.MatchString(id) {
		return ""
	}
	return id
}

func (q reviewRequest) resolveRange() reviewRange {
	words := strings.Fields(q.scope)
	if len(words) > 1 {
		switch words[0] {
		case "base":
			return reviewRange{base: reviewSHA(q.repo, words[1]), head: reviewSHA(q.repo, "HEAD")}
		case "commit":
			return reviewRange{head: reviewSHA(q.repo, words[1]), exact: true}
		}
	}
	return reviewRange{}
}

func (q reviewRequest) record(r reviewRange, answer *Obj, count any) {
	row := O("id", randomUUID(), "at", isoNow(), "host", q.host, "model", answer.Get("model"), "bound", answer.Get("bound"),
		"reportedModel", answer.Get("reportedModel"), "effort", reviewOptional(q.effort),
		"base", reviewOptional(r.base), "head", reviewOptional(r.head), "exact", r.exact, "status", answer.Get("status"), "findings", count)
	file := filepath.Join(cloneStateDirSpawn(q.repo, true), bsReviewsFile)
	if err := appendCommandRow(file, row); err != nil {
		fmt.Fprintf(os.Stderr, "host-review: the review was not recorded (%s)\n", errCode(err, err.Error()))
	}
}

func reviewEffortValid(effort string) bool {
	return slices.Contains([]string{"high", "xhigh", "max", "ultra"}, effort)
}

func (l reviewLauncher) review(q reviewRequest) *Obj {
	switch q.host {
	case "pi":
		return q.unavailable("pi invocation was not measured")
	case "codex":
		if q.model == "" {
			return q.unavailable(reviewBadModel)
		}
		if !reviewEffortValid(q.effort) {
			return q.unavailable(reviewBadEffort)
		}
	case "claude", "cursor":
	default:
		return q.unavailable("unknown host")
	}
	bin := l.resolve(q.host)
	missing := q.host + " binary is absent"
	if q.host == "cursor" {
		missing = "cursor agent binary is absent"
	}
	if bin == "" && (q.host == "codex" || q.repo == "" || jsTrim(q.scope) == "") {
		return q.unavailable(missing)
	}
	if q.repo == "" {
		return q.unavailable("no repository was named")
	}
	if jsTrim(q.scope) == "" {
		return q.unavailable("no review scope was named")
	}
	r := q.resolveRange()
	var answer *Obj
	switch {
	case bin == "":
		answer = q.unavailable(missing)
	case q.host == "cursor":
		answer = l.cursor(q, bin)
	case q.host == "claude":
		answer = l.claude(q, bin, r)
	default:
		text, reason := l.codex(q, bin, "CODEX-REVIEW-LEAF: "+q.prompt(), false)
		if reason != "" {
			answer = q.unavailable(reason)
		} else {
			answer = q.parse(text)
		}
	}
	findings, _ := answer.Get("findings").([]any)
	q.record(r, answer, len(findings))
	return answer
}

func verdictStatus(text string) string {
	last := ""
	for line := range strings.SplitSeq(text, "\n") {
		if line = jsTrim(line); strings.HasPrefix(line, "VERDICT:") {
			last = line
		}
	}
	if m := reviewVerdict.FindStringSubmatch(last); m != nil {
		switch m[1] {
		case "APPROVE":
			return "clean"
		case "REQUEST CHANGES":
			return "blocking"
		case "EVIDENCE-LIMITED":
			return "evidence-limited"
		}
	}
	return "unparsed"
}

func (l reviewLauncher) promptFile(q reviewRequest, args []string) int {
	fail := func(reason string) int { fmt.Fprintln(os.Stderr, "host-review: unavailable — "+reason); return 2 }
	if q.host != "codex" {
		return fail("--prompt-file runs Codex only: pass --host codex")
	}
	if !reviewEffortValid(q.effort) {
		return fail(reviewBadEffort)
	}
	if q.repo == "" {
		return fail("no repository was named (--repo)")
	}
	if q.model == "" {
		return fail(reviewBadModel)
	}
	var r reviewRange
	if slices.Contains(args, "--range") {
		input := reviewArg(args, "--range", "")
		if m := reviewTwoRefs.FindStringSubmatch(input); m != nil && !strings.Contains(input, "...") {
			r.base, r.head = reviewSHA(q.repo, m[1]), reviewSHA(q.repo, m[2])
		}
		if r.base == "" || r.head == "" {
			return fail("--range must be <base>..<head>, two revisions this repository has (got " + stringify(input) + ")")
		}
	}
	prompt, err := os.ReadFile(reviewArg(args, "--prompt-file", ""))
	if err != nil {
		return fail("the prompt file could not be read: " + errCode(err, err.Error()))
	}
	if jsTrim(string(prompt)) == "" {
		return fail("the prompt file is empty")
	}
	bin := l.resolve(q.host)
	if bin == "" {
		return fail("codex binary is absent")
	}
	text, reason := l.codex(q, bin, string(prompt), slices.Contains(args, "--skip-git-repo-check"))
	status, bound := "unavailable", "unproven"
	if reason == "" && jsTrim(text) != "" {
		status, bound = verdictStatus(text), "pinned"
	}
	q.record(r, O("model", q.model, "bound", bound, "status", status), nil)
	if reason != "" {
		return fail(reason)
	}
	if jsTrim(text) == "" {
		return fail("codex returned an empty final message")
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	fmt.Print(text)
	return 0
}
