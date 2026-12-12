package hooks

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (c checkRunner) checkHints(row *Obj, tail *checkTail, previous string) {
	if c.found.root != "" {
		if line := c.removedTestsLine(row, tail.counter.result()); line != "" {
			checkNote("%s", line)
		}
	}
	minimum, err := strconv.ParseFloat(jsTrim(os.Getenv("QUALITY_HARNESS_PROSE_HINT_MS")), 64)
	if err != nil || !isInteger(minimum) || minimum < 0 || minimum > 9007199254740991 {
		minimum = 60000
	}
	if c.fast || checkMillis(row) < minimum {
		return
	}
	const proseHint = "this run followed a change to nothing but text documents since the last full pass. If this project's check does not " +
		"read them, a \"prose\": [...] list in .quality-harness.json lets a later change to them alone reuse this pass (a check that does " +
		"read them makes that reuse wrong, so the declaration is the project owner's to approve); a \"fastCheck\" is the other lever (ADR-081)."
	if previous != "" && onlyTextChangedSince(c.root, previous) && firstMentionHere(c.root, proseHint) {
		checkNote("%s", proseHint)
	}
	if fastCheckCommand(c.root) == "" {
		if hint := fastCheckHint(c.root); firstMentionHere(c.root, hint) {
			checkNote("%s", hint)
		}
	}
}

func previousCheckHead(root, command string) string {
	data, err := os.ReadFile(filepath.Join(stateDir(root), "checks.jsonl"))
	if err != nil {
		return ""
	}
	var head, tree string
	for line := range strings.SplitSeq(string(data), "\n") {
		r, e := parseJSON(line)
		if e != nil || !strict(get(r, "command"), command) || checkEventName(r) != "check.passed" {
			continue
		}
		if id, ok := dig(r, "after", "head").(string); ok {
			head, tree = id, strOr(dig(r, "after", "tree"))
		}
	}
	if !checkTreeHash.MatchString(head) {
		return ""
	}
	found := git(10*time.Second, nil, "-C", root, "rev-parse", "--verify", "-q", head+"^{tree}")
	if found.err != nil || found.status != 0 || strings.TrimSpace(found.stdout) != tree {
		return ""
	}
	return head
}

var textDocument = regexp.MustCompile(`(?i)\.(?:md|mdx|txt|rst)$`)

func onlyTextChangedSince(root, head string) bool {
	changed := git(10*time.Second, nil, "-C", root, "diff", "--no-renames", "--raw", "-z", head, "--")
	untracked := git(10*time.Second, nil, "-C", root, "ls-files", "-z", "--others", "--exclude-standard")
	if changed.err != nil || changed.status != 0 || untracked.err != nil || untracked.status != 0 {
		return false
	}
	regular := func(mode string) bool { return mode == "000000" || mode == "100644" }
	fields := strings.Split(changed.stdout, "\x00")
	if len(fields)%2 != 1 || fields[len(fields)-1] != "" {
		return false
	}
	anyPath := false
	for i := 0; i+1 < len(fields); i += 2 {
		if !strings.HasPrefix(fields[i], ":") || !textDocument.MatchString(fields[i+1]) {
			return false
		}
		modes := strings.Fields(fields[i][1:])
		if len(modes) < 2 || !regular(modes[0]) || !regular(modes[1]) {
			return false
		}
		anyPath = true
	}
	for file := range strings.SplitSeq(untracked.stdout, "\x00") {
		if file == "" {
			continue
		}
		info, err := os.Lstat(filepath.Join(root, file))
		if err != nil || !info.Mode().IsRegular() || !textDocument.MatchString(file) {
			return false
		}
		anyPath = true
	}
	return anyPath
}

const fastCheckLever = "No \"fastCheck\" is declared in .quality-harness.json (one shell command, run from the repository root). With one, " +
	"`qh-check --commit` runs it and commits on its pass; a push still needs the full check (ADR-081, ADR-100). Which tests may " +
	"stand in for the suite is the project owner's call."

var (
	testmonComment     = regexp.MustCompile(`(?m)(^|\s)#.*$`)
	testmonHeader      = regexp.MustCompile(`^\s*\[\[?\s*([^\]]+?)\s*\]\]?\s*$`)
	testmonPoetry      = regexp.MustCompile(`^tool\.poetry\.(?:dependencies|dev-dependencies|group\.[^.\]]+\.dependencies)$`)
	testmonKey         = regexp.MustCompile(`^\s*["']?pytest-testmon["']?\s*=`)
	testmonRequirement = regexp.MustCompile(`(?m)^\s*pytest-testmon\s*(?:[<>=!~;\[]|$)`)
	testmonDeclared    = regexp.MustCompile(`["']pytest-testmon\s*(?:[<>=!~;\[][^"'\n]*)?["']`)
	testmonDeps        = regexp.MustCompile(`^\s*dependencies\s*=\s*\[`)
	testmonGroup       = regexp.MustCompile(`^\s*["']?[\w.-]+["']?\s*=\s*\[`)
	testmonInline      = regexp.MustCompile(`\{[^{}]*\}`)
	testmonStrings     = regexp.MustCompile(`["'][^"']*["']`)
)

func testmonManifest(root string) string {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(root, name))
		return testmonComment.ReplaceAllString(string(b), "$1")
	}
	table := ""
	inArray := false
	for line := range strings.SplitSeq(read("pyproject.toml"), "\n") {
		if m := testmonHeader.FindStringSubmatch(line); m != nil {
			table = strings.Join(strings.Fields(m[1]), "")
			inArray = false
			continue
		}
		if testmonPoetry.MatchString(table) && testmonKey.MatchString(line) {
			return "pyproject.toml"
		}
		if (table == "project" && testmonDeps.MatchString(line)) || ((table == "project.optional-dependencies" || table == "dependency-groups") && testmonGroup.MatchString(line)) {
			inArray = true
		}
		if inArray {
			if testmonDeclared.MatchString(testmonInline.ReplaceAllString(line, "")) {
				return "pyproject.toml"
			}
			if strings.Contains(testmonStrings.ReplaceAllString(line, ""), "]") {
				inArray = false
			}
		}
	}
	files, _ := os.ReadDir(root)
	for _, file := range files {
		name := file.Name()
		if strings.HasPrefix(name, "requirements") && strings.HasSuffix(name, ".txt") && testmonRequirement.MatchString(read(name)) {
			return name
		}
	}
	return ""
}

func fastCheckHint(root string) string {
	manifest, _ := checkReadObject(filepath.Join(root, "package.json"))
	for _, deps := range []string{"dependencies", "devDependencies"} {
		if !isUndefined(dig(manifest, deps, "vitest")) {
			return fastCheckLever + " Its runner offers one: `npx vitest run --changed` (vitest, in package.json), which passes on a change no test covers."
		}
	}
	if source := testmonManifest(root); source != "" {
		return fastCheckLever + " Its runner offers one: `pytest --testmon` (pytest-testmon, in " + source + "), with `.testmondata*` in .gitignore, since a data file the run writes would change the tree it checks."
	}
	return fastCheckLever
}

// Only the tail is needed for advice. Unlike pass reuse this calculation
// tolerates torn rows, and stops at this run in case another writer followed.
func slowRunLineAfter(root string, record *Obj) string {
	f, err := os.Open(filepath.Join(stateDir(root), "checks.jsonl"))
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return ""
	}
	off := max(0, info.Size()-(1<<20))
	data := make([]byte, info.Size()-off)
	if _, err := f.ReadAt(data, off); err != nil {
		return ""
	}
	s := string(data)
	if off > 0 {
		_, s, _ = strings.Cut(s, "\n")
	}
	var times []float64
	for line := range strings.SplitSeq(s, "\n") {
		r, e := parseJSON(line)
		if e != nil {
			continue
		}
		if strict(get(r, "id"), record.Get("id")) {
			times = slices.DeleteFunc(times[max(0, len(times)-20):], math.IsNaN)
			if len(times) < 5 {
				return ""
			}
			slices.Sort(times)
			median, ms := times[(len(times)-1)/2], checkMillis(record)
			if median <= 0 || math.IsNaN(ms) || ms < 1.5*median {
				return ""
			}
			return fmt.Sprintf("this run took %.1f s, %.1fx the median %.1f s of its last %d passes", ms/1000, ms/median, median/1000, len(times))
		}
		if strict(get(r, "command"), record.Get("command")) && isUndefined(get(r, "reusedFrom")) && checkEventName(r) == "check.passed" {
			times = append(times, checkMillis(r))
		}
	}
	return ""
}
