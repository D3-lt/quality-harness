package propose

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, text := range files {
		file := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const skill = "---\r\nname: demo\r\ndescription: >-\r\n  Use when the user asks to mark it done,\r\n  tick off a task, or to audit a run\r\n---\r\n"
const valid = `{"mutations":[{"label":"l","file":"skills/demo/SKILL.md","from":"tick off a task","to":"","tests":[]}]}`

func coverage(t *testing.T, root, tests string) map[string]string {
	t.Helper()
	found, _ := proposals(root, tests)
	result := map[string]string{}
	for _, c := range found {
		result[c.From] = c.coverage
	}
	return result
}

func TestProposeRoutingClauses(t *testing.T) {
	raw := "Do the thing. Use when the user asks to mark a task done, tick off a task, " +
		"or wants a second opinion; then do not use for implementation work — /usr/bin/env demo, " +
		"\x60/quality-harness:demo\x60 runs it, " + strings.Repeat("x", 141)
	got := descriptionClauses(description("---\ndescription: \"" + raw + "\"\n---\n"))
	want := []string{"Use when the user asks to mark a task done", "tick off a task", "wants a second opinion", "do not use for implementation work"}
	if !slices.Equal(got, want) {
		t.Fatalf("clauses %q, want %q", got, want)
	}
	root := fixture(t, map[string]string{
		"skills/demo/SKILL.md":  skill + "Remember to tick off a task afterwards.",
		"tests/nested/SKILL.md": "---\ndescription: a claim in a test fixture\n---\n",
		"vendor/SKILL.md":       skill,
		"qa/demo.spec.js":       "to audit a run",
	})
	if got := coverage(t, root, "tests"); !maps.Equal(got, map[string]string{
		"Use when the user asks to mark it done": "unasserted", "to audit a run": "asserted",
	}) {
		t.Fatalf("non-unique or test fixture proposed: %v", got)
	}
}

func TestProposeShippedToolsAndFlags(t *testing.T) {
	root := fixture(t, map[string]string{
		"bin/demo-gate": "", "bin/other": "", "scripts/ship.sh": "--apply", "bin/shim.cmd": "",
		"scripts/tool.mjs": "--script", "cmd/demo/main.go": "--native", "cmd/demo/main_test.go": "--test-only demo-gate",
		"guide.md": "Use demo-gate and ship. Skip other-later and _other and shim. " +
			"Pass --apply --native --script --test-only --pager a--apply and --. Never --apply.",
	})
	got := coverage(t, root, "tests")
	want := map[string]string{"demo-gate": "asserted", "ship": "unasserted", "--native": "unasserted", "--script": "unasserted"}
	if !maps.Equal(got, want) {
		t.Fatalf("tools and flags %v, want %v", got, want)
	}
}

func TestProposeCoverage(t *testing.T) {
	const perSource = "qa/tests/mutations/skills/demo/SKILL.md.json"
	const legacy = "qa/tests/mutations.json"
	for _, tc := range []struct{ name, file, text, want string }{
		{"legacy", legacy, `{"note":"tick off a task"}`, "catalogued"},
		{"oversized", legacy, strings.Repeat(" ", maxFileBytes) + valid, "unproven"},
		{"bad", perSource, "bad JSON: tick off a task", "unproven"},
		{"wrong shape", perSource, `{"note":"tick off a task"}`, "unproven"},
		{"partial", perSource, `{"mutations":[{"from":"tick off a task"}]}`, "unproven"},
		{"invalid only", perSource, strings.Replace(valid, `"tests":[]`, `"tests":[],"only":null`, 1), "unproven"},
		{"invalid test", perSource, strings.Replace(valid, "[]", "[null]", 1), "unproven"},
		{"in metadata", perSource, strings.Replace(valid, `"from"`, `"from":"other","note"`, 1), "unasserted"},
		{"entry", perSource, valid, "catalogued"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t, map[string]string{
				"skills/demo/SKILL.md": skill, tc.file: tc.text,
				"qa/tests/assertions": "to audit a run",
			})
			for _, dir := range []string{"qa/tests/", "qa\\tests"} {
				got := coverage(t, root, dir)
				if got["tick off a task"] != tc.want || got["to audit a run"] != "asserted" {
					t.Fatalf("coverage %v", got)
				}
			}
		})
	}
}

func TestProposeCLI(t *testing.T) {
	root := fixture(t, map[string]string{
		"skills/demo/SKILL.md": skill, "tests/assertions": "to audit a run",
		"tests/mutations/skills/demo/SKILL.md.json": valid,
	})
	var out strings.Builder
	run([]string{root, "--json"}, &out)
	var doc struct{ Mutations []map[string]any }
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil || len(doc.Mutations) != 1 {
		t.Fatal(out.String())
	}
	m := doc.Mutations[0]
	tests, ok := m["tests"].([]any)
	if !ok || len(tests) != 0 || len(m) != 6 || m["only"] != "" || m["from"] != "Use when the user asks to mark it done" || m["to"] != "" ||
		m["file"] != "skills/demo/SKILL.md" || m["label"] != "routing-clause: skills/demo/SKILL.md — Use when the user asks to mark it done" {
		t.Fatal(out.String())
	}
	out.Reset()
	run([]string{"--tests", "tests", root}, &out)
	if !strings.Contains(out.String(), "1 asserted by a test, 1 catalogued for the runner, 1 neither.") ||
		strings.Contains(out.String(), "tick off a task") {
		t.Fatal(out.String())
	}
	unread := fixture(t, map[string]string{"SKILL.md": skill, "tests/mutations/x.json": "??", "tests/assertions": "to audit a run"})
	out.Reset()
	run([]string{unread, "--all"}, &out)
	if !strings.Contains(out.String(), "2 unproven: a catalogue file could not be read (tests/mutations/x.json)") ||
		!strings.Contains(out.String(), "tick off a task") {
		t.Fatal(out.String())
	}
	out.Reset()
	run([]string{unread, "--json"}, &out)
	if !strings.Contains(out.String(), `"mutations": []`) {
		t.Fatal(out.String())
	}
}
