package verify

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/D3-lt/quality-harness/core/hooks"
)

type inversion struct {
	hunk
	header   string
	original []string
}

func inverseHunks(dir, text, base string) ([]inversion, error) {
	files, _, err := stage(dir, text, base)
	if err != nil {
		return nil, err
	}
	var problems []string
	var inverses []inversion
	for _, p := range files {
		now := linesOf(p.text)
		shift := 0
		for _, h := range p.hunks {
			old := p.old[h.start:h.end]
			start := h.start + shift
			end := start + len(h.body)
			shift += len(h.body) - len(old)
			around := func(lines []string) []string { return lines[min(len(lines), max(0, start-1)):min(len(lines), end+1)] }
			switch {
			case slices.Equal(h.body, old):
				problems = append(problems, fmt.Sprintf("%s: not landed on %s: its lines there are already its body", h.location(), base))
			case len(h.body) > 0 && (end > len(now) || !slices.Equal(now[start:end], h.body)):
				problems = append(problems, fmt.Sprintf("%s: not landed: its body is not at line %d of %s", h.location(), start+1, h.path))
			case !slices.Equal(around(now), around(p.updated)):
				problems = append(problems, fmt.Sprintf("%s: not landed: the lines around line %d of %s are not the ones the plan leaves there", h.location(), start+1, h.path))
			case slices.ContainsFunc(old, func(line string) bool { return strings.HasPrefix(line, "@@") }):
				problems = append(problems, h.location()+": a line it replaced starts with @@, which a plan body cannot carry")
			default:
				var header string
				switch {
				case len(h.body) > 0 && len(old) > 0:
					header = fmt.Sprintf("@@ %s %d-%d replace", h.path, start+1, end)
				case len(h.body) > 0:
					header = fmt.Sprintf("@@ %s %d-%d delete", h.path, start+1, end)
				case len(now) == 0: // No insertion point in a completely emptied file.
				case start == 0:
					header = fmt.Sprintf("@@ %s 1 insert-before", h.path)
				default:
					header = fmt.Sprintf("@@ %s %d insert-after", h.path, start)
				}
				inverses = append(inverses, inversion{hunk: h, header: header, original: old})
			}
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("the plan is refused, nothing was run:\n  - %s", strings.Join(problems, "\n  - "))
	}
	slices.SortFunc(inverses, func(a, b inversion) int { return cmp.Compare(a.line, b.line) })
	return inverses, nil
}

func inversePlan(inverses []inversion) string {
	ordered := slices.Clone(inverses)
	slices.SortStableFunc(ordered, func(a, b inversion) int {
		if a.path != b.path {
			return strings.Compare(a.path, b.path)
		}
		return cmp.Compare(a.start, b.start)
	})
	// Adjacent deletions share the same insertion point after the plan lands.
	var headers []string
	joined := map[string][]string{}
	for _, inv := range ordered {
		if _, ok := joined[inv.header]; !ok {
			headers = append(headers, inv.header)
		}
		joined[inv.header] = append(joined[inv.header], inv.original...)
	}
	var result strings.Builder
	for _, header := range headers {
		fmt.Fprintln(&result, header)
		for _, line := range joined[header] {
			fmt.Fprintln(&result, line)
		}
	}
	return result.String()
}

type challenge struct {
	label, why string
	reached    []inversion
}

var invariantName = regexp.MustCompile("`([^`]+)`")

func invariantSites(task, name string, inverses []inversion) []challenge {
	lines, _ := section(task, "Invariants")
	var bullets []string
	for _, line := range lines {
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			bullets = append(bullets, strings.TrimSpace(line[2:]))
		} else if len(bullets) > 0 && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && strings.TrimSpace(line) != "" {
			bullets[len(bullets)-1] += " " + strings.TrimSpace(line)
		}
	}
	var runs []challenge
	for _, bullet := range bullets {
		summary := strings.Join(strings.Fields(strings.ReplaceAll(bullet, "·", "-")), " ")
		run := challenge{label: bullet, why: "the invariant broken through " + name + ": " + summary}
		names := invariantName.FindAllStringSubmatch(bullet, -1)
		for _, inv := range inverses {
			path := portable(inv.path)
			for _, matched := range names {
				token := strings.TrimSuffix(strings.TrimSpace(matched[1]), "()")
				if token == "" {
					continue
				}
				contains := func(line string) bool { return strings.Contains(line, token) }
				if token == path || strings.HasSuffix(path, "/"+token) || slices.ContainsFunc(inv.body, contains) || slices.ContainsFunc(inv.original, contains) {
					run.reached = append(run.reached, inv)
					break
				}
			}
		}
		runs = append(runs, run)
	}
	return runs
}

var (
	verdictRow  = regexp.MustCompile(`(?m)^- \S+ · \S+ · mutant (killed|survived|inconclusive) · exit -?\d+ ·`)
	verdictExit = map[string]int{"killed": 0, "survived": 1, "inconclusive": 4}
)

func (v *run) runInverse(c challenge) (string, string) {
	dir, err := os.MkdirTemp("", "qh-inverse-")
	if err != nil {
		return "", err.Error()
	}
	defer os.RemoveAll(dir)
	plan := filepath.Join(dir, "inverse.plan")
	if err := os.WriteFile(plan, []byte(inversePlan(c.reached)), 0600); err != nil {
		return "", err.Error()
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err.Error()
	}
	args := []string{"adr-verify", v.task, "--cwd", v.cwd, "--mutant-plan", plan, "--why", c.why}
	p := hooks.RunBounded(hooks.Process{Context: v.ctx, Name: exe, Args: args, Timeout: 2*v.fenceTimeout() + 5*time.Minute, Grace: 5 * time.Second})
	output := p.Stdout + p.Stderr
	if p.TimedOut {
		v.recoverMutant(false)
		return "", output + "\nthe --mutant-plan run did not end within its bound; no verdict was observed"
	}
	if p.Err != nil {
		return "", p.Err.Error()
	}
	if found := verdictRow.FindAllStringSubmatch(output, -1); len(found) == 1 && verdictExit[found[0][1]] == p.Code {
		return found[0][1], output
	}
	return "", output
}

func (v *run) inverse() int {
	mode := v.opts.first("--inverse", "--break-invariants")
	path := v.opts[mode]
	data, err := readFile(path)
	if err != nil {
		return v.fail("the plan could not be read: %s: %v", path, err)
	}
	if !utf8.Valid(data) {
		return v.fail("the plan could not be read: %s: not UTF-8", path)
	}
	v.cwd = resolved(v.cwd)
	base := v.opts["--before"]
	if base == "" {
		base = "HEAD"
	}
	inverses, err := inverseHunks(v.cwd, normalize(string(data)), base)
	if err != nil {
		return v.fail("%v", err)
	}
	name := filepath.Base(path)
	var challenges []challenge
	words := map[string]string{"killed": "killed", "survived": "survived", "inconclusive": "inconclusive", "": "not run"}
	if mode == "--break-invariants" {
		challenges = invariantSites(v.text, name, inverses)
		words["killed"], words["survived"] = "guarded", "unguarded"
	} else {
		for _, inv := range inverses {
			label := fmt.Sprintf("%s (plan line %d)", inv.description(), inv.line)
			why := fmt.Sprintf("the inverse of plan line %d (%s) of %s", inv.line, inv.description(), name)
			challenges = append(challenges, challenge{label: label, why: why, reached: []inversion{inv}})
		}
	}
	survived, unjudged := false, false
	for _, c := range challenges {
		if err := v.ctx.Err(); err != nil {
			return v.unrun(err)
		}
		if len(c.reached) == 0 {
			fmt.Fprintln(v.out, "unread       "+c.label)
			continue
		}
		empty := map[string]bool{}
		for _, inv := range c.reached {
			if inv.header == "" {
				empty[inv.path] = true
			}
		}
		if len(empty) > 0 {
			fmt.Fprintf(v.out, "not run      %s\n    every line of %s was deleted, and a plan cannot address a line in an empty file\n", c.label, strings.Join(slices.Sorted(maps.Keys(empty)), ", "))
			unjudged = true
			continue
		}
		verdict, output := v.runInverse(c)
		fmt.Fprintf(v.out, "%-12s %s\n", words[verdict], c.label)
		if verdict == "" {
			tail := strings.Split(strings.TrimSpace(output), "\n")
			for _, line := range tail[max(0, len(tail)-5):] {
				fmt.Fprintln(v.out, "    "+line)
			}
		}
		survived = survived || verdict == "survived"
		unjudged = unjudged || verdict == "" || verdict == "inconclusive"
	}
	if survived {
		return 1
	}
	if unjudged {
		return 4
	}
	return 0
}
