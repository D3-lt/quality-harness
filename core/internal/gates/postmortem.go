package gates

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"adrlint/textx"
)

var (
	frontmatter       = regexp.MustCompile("(?s)^---\n(.*?)\n---\n")
	date              = regexp.MustCompile(`(?m)^date:` + sp + "*" + digit + "{4}-" + digit + "{2}-" + digit + "{2}" + sp + "*$")
	category          = regexp.MustCompile("(?m)^category:" + sp + "*(" + nonSpace + "+)" + sp + "*$")
	severity          = regexp.MustCompile("(?m)^severity:" + sp + "*(" + nonSpace + "+)" + sp + "*$")
	filesChanged      = regexp.MustCompile("(?m)^files_changed:" + sp + "*\n" + sp + "+-" + sp + "+" + nonSpace)
	tags              = regexp.MustCompile(`(?m)^tags:` + sp + `*\[.+\]` + sp + "*$")
	postmortemHeading = regexp.MustCompile("^## (.+?)" + sp + "*$")
)

func checkPostmortem(text string) findings {
	var f findings
	fm := frontmatter.FindStringSubmatch(text)
	if fm == nil {
		f.fail("no YAML frontmatter block")
		return f
	}
	front := fm[1]
	if !date.MatchString(front) {
		f.advise("frontmatter: date missing or not YYYY-MM-DD")
	}
	oneOf := func(name string, pattern *regexp.Regexp, options ...string) {
		match := pattern.FindStringSubmatch(front)
		if match == nil || !slices.Contains(options, strings.Trim(match[1], "'\"")) {
			f.advise(fmt.Sprintf("frontmatter: %s missing or not one of ['%s']", name, strings.Join(options, "', '")))
		}
	}
	oneOf("category", category, "data-integrity", "inconsistency", "logic-error", "missing-validation", "null-safety", "performance", "race-condition", "security", "silent-failure", "type-error")
	oneOf("severity", severity, "critical", "low", "medium")
	if !filesChanged.MatchString(front) {
		f.advise("frontmatter: files_changed missing or empty list")
	}
	if !tags.MatchString(front) {
		f.advise("frontmatter: tags missing or not [a, b] list form")
	}

	// The postmortem schema has its own literal triple-backtick fences.
	secs := map[string][]string{}
	current, inFence := "", false
	for _, line := range splitlines(text[len(fm[0]):]) {
		if strings.HasPrefix(strings.TrimLeftFunc(line, textx.IsSpace), fence) {
			inFence = !inFence
		}
		if h := postmortemHeading.FindStringSubmatch(line); !inFence && h != nil {
			current = h[1]
			secs[current] = nil
		} else if current != "" {
			secs[current] = append(secs[current], line)
		}
	}
	for _, s := range []string{"Symptom", "Context", "Root Cause", "Investigation", "Fix", "Lesson"} {
		lines, ok := secs[s]
		if !ok {
			f.advise("missing section ## " + s)
		} else if strip(strings.Join(lines, "\n")) == "" {
			f.fail("section ## " + s + " is empty")
		}
	}
	fix := strings.Join(secs["Fix"], "\n")
	if !strings.Contains(fix, "### Before") || !strings.Contains(fix, "### After") || strings.Count(fix, fence) < 4 {
		f.fail("## Fix must contain ### Before and ### After fenced code blocks")
	}
	if root, ok := secs["Root Cause"]; ok && !strings.Contains(strings.Join(root, "\n"), fence) {
		f.fail("## Root Cause must include the offending code in a fenced block")
	}
	return f
}

func (g gate) postmortems(paths []string) int {
	code := 0
	for _, path := range paths {
		text, err := readText(path)
		if err != nil {
			return g.cannotRun(path, err)
		}
		code = max(code, g.report(shown(path), checkPostmortem(text)))
	}
	return code
}
