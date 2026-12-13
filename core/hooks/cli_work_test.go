package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func workFixture(t testing.TB, files map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	var listing []string
	for name, text := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
		listing = append(listing, name)
	}
	slices.Sort(listing)
	return root, listing
}

func workRecord(title, status string) string {
	return "# " + title + "\n\n**Status:** " + status + "\n\n## Context\n\nx\n\n## Decision\n\ny\n"
}

func TestWorkNextAcceptedOwnership(t *testing.T) {
	const (
		first  = "docs/adr/tasks/T1.md"
		second = "docs/adr/tasks/T2.md"
		third  = "docs/adr/tasks/T3.md"
	)
	root, listing := workFixture(t, map[string]string{
		"docs/adr/ADR-001-first.md":  workRecord("ADR-001: first", "Accepted"),
		"docs/adr/ADR-002-second.md": workRecord("ADR-002: second", "Proposed"),
		first:                        "# Task ADR-001-T1: one\n\n## Acceptance\n\ntrue\n",
		second:                       "# Task ADR-002-T2: two\n\n## Acceptance\n\ntrue\n",
		third:                        "# Task ADR-001-T3: three\n\n## Acceptance\n\ntrue\n\n## Verification Log\n- 2026-09-10 · tool · exit 0\n",
		"docs/adr/tasks/README.md":   "Task | Status\n---|---\n[T1](T1.md) | done\nT2 | pending\nT3 | done\n",
	})
	text := `{"ready":[{"path":"docs/adr/tasks/T1.md"},{"path":"docs/adr/tasks/T2.md"},{"path":"docs/adr/tasks/ignored.md"}],"done":[{"path":"docs/adr/tasks/T3.md"}]}`
	calls := 0
	run := func(cwd string, args []string, input []byte, budget time.Duration, limit int) (int, string, string) {
		if cwd != root || !slices.Equal(args, []string{filepath.Join(root, "docs", "adr", "tasks"), "--json"}) || budget != time.Minute {
			t.Fatalf("bad readiness query %q, %q, %v", cwd, args, budget)
		}
		calls++
		return 0, text, ""
	}
	s := workObserve(root, listing, run)
	if calls != 2 || s.Look != "ok" || s.Accepted != 1 || s.Undecided != 1 || s.Tasks != 3 || !slices.Equal(s.Ready, []string{first}) || !slices.Equal(s.NotYetDecided, []string{second}) || !slices.Equal(s.ReadyButClaimedDone, []string{first}) || !slices.Equal(s.Unbacked, []string{first}) || s.Next == nil || s.Next.ID != "adr-verify" {
		t.Fatalf("calls=%d, state=%+v\n%s", calls, s, s.text())
	}
	if !strings.Contains(s.text(), "1 task is both READY and claimed done without evidence") {
		t.Fatal(s.text())
	}
	text = `{"ready":[{"path":"docs/adr/tasks/T1.md","unproven":"lock --relock --replace-hashes"}]}`
	s = workObserve(root, listing, run)
	if s.Next == nil || !strings.Contains(s.Next.Remedy, "--relock --replace-hashes "+first) {
		t.Fatal(s.text())
	}
	text = `{"ready":[{"path":"docs/adr/tasks/T1.md","unproven":"could not be read — the file is there"}]}`
	s = workObserve(root, listing, run)
	if len(s.Unbacked) != 0 || len(s.Ready) != 0 || !slices.Equal(s.LockUnreadable, []string{first}) || len(s.ReadinessUnproven) != 1 {
		t.Fatal(s.text())
	}
	text = `{"ready":[],"stopped":[{"path":"docs/adr/tasks/T1.md","unreadable":true}]}`
	s = workObserve(root, listing, run)
	if len(s.Unbacked) != 0 || len(s.ReadinessUnproven) != 1 {
		t.Fatal(s.text())
	}
}

func TestWorkNextInstalledCommands(t *testing.T) {
	root, files := workFixture(t, map[string]string{
		"docs/adr/ADR-001-first.md": workRecord("ADR-001: first", "Accepted"),
	})
	bundle, _ := workFixture(t, map[string]string{".claude-plugin/bundle.json": "{}"})
	t.Setenv("CLAUDE_PLUGIN_ROOT", bundle)
	core := workObserve(root, files, nil)
	if core.Next == nil || core.Next.ID != "adr-write-no-tasks" || !strings.Contains(core.Next.Entry, "tasks") {
		t.Fatalf("core must give a usable next step: %+v", core.Next)
	}
	for _, stage := range core.Stages {
		if strings.Contains(stage.Entry, "/quality-harness:") {
			t.Errorf("missing skill in core: %s", stage.Entry)
		}
		if stage.ID == "adr-execute" && !strings.Contains(stage.Entry, "adr-verify") {
			t.Errorf("ready task needs an installed command: %s", stage.Entry)
		}
	}
	core.UnmarkedArchives = []string{"old"}
	core.Next = nil
	core.Records, core.Accepted, core.Undecided = 0, 0, 1
	out := core.text()
	if !strings.Contains(out, "qh adr-retire-check --adopt") || !strings.Contains(out, "qh adr-state") || strings.Contains(out, "/quality-harness:") || strings.Contains(out, "implement a ready task") {
		t.Fatalf("unavailable command in core guidance: %s", out)
	}
	if err := os.Mkdir(filepath.Join(bundle, "skills"), 0755); err != nil {
		t.Fatal(err)
	}
	full := workObserve(root, files, nil)
	if full.Next == nil || full.Next.Entry != "/quality-harness:adr-write" {
		t.Fatalf("core changed the full workflow: %+v", full.Next)
	}
}

func TestWorkNextObservationStates(t *testing.T) {
	root, listing := workFixture(t, map[string]string{
		"docs/adr/0001-record.md":           workRecord("1. A", "Accepted"),
		"docs/adr/0002-dropped/tasks/T1.md": "## Acceptance\n",
		"docs/specs/nested/one.md":          "**Status:** Draft\n",
	})
	s := workObserve(root, append(listing, "docs/adr/0002-dropped/tasks/T2.md"), nil)
	if s.Look != "ok" || s.Tasks != 1 || s.Missing != 1 || len(s.Ownerless) != 1 || len(s.ReadinessUnproven) != 1 || len(s.NestedSpecs) != 1 || s.Next != nil || !strings.Contains(s.text(), "1 task directory has no record owning it") {
		t.Fatalf("%+v\n%s", s, s.text())
	}
	s = workObserve(root, nil, nil)
	if s.Look != "UNPROVEN" || s.Layer != "" || s.Next != nil || !strings.Contains(s.text(), "could-not-look") {
		t.Fatal(s.text())
	}
	raw, err := json.Marshal(s)
	if err != nil || strings.Contains(string(raw), `"layer"`) || !strings.Contains(string(raw), `"unmarkedArchives":[]`) {
		t.Fatalf("%s (%v)", raw, err)
	}
	s = workObserve(root, []string{}, nil)
	if s.Next == nil || s.Next.ID != "core" || s.Layer != "core" {
		t.Fatal(s.text())
	}
	s = workObserve(root, []string{"docs/adr/09-bad.adoc"}, nil)
	if s.Look != "PARTIAL" || s.Next != nil || len(s.PartialBecause) != 1 || !strings.Contains(s.text(), "its format (.adoc)") {
		t.Fatal(s.text())
	}
	s = workObserve(root, []string{"docs/adr/0001-record.md"}, nil)
	if s.Next == nil || s.Next.ID != "adr-write-no-tasks" {
		t.Fatal(s.text())
	}
}

func TestWorkNextMaskedSpecStatus(t *testing.T) {
	const ready = "**Status:** Ready-for-ADR"
	for _, input := range []string{
		"```\n" + ready + "\n```",
		"1. ```\n   " + ready + "\n   ```",
		"- ~~~\n  " + ready + "\n  ~~~",
		"````\n```\n" + ready + "\n```\n````",
		"```\n        ```\n" + ready + "\n```",
		"<!-- " + ready + " -->",
		"<pre>\n" + ready + "\n</pre>",
		"<code>\n" + ready + "\n</code>",
		"<div title=\"" + ready + "\"></div>",
		"    " + ready,
		"\t" + ready,
		"    first\n    " + ready,
		"`" + ready + "`",
	} {
		text := "**Status:** Draft\n\n" + input
		if got := workSpecStatus(text); got != "draft" {
			t.Errorf("%q => %q", input, got)
		}
	}
	for _, text := range []string{ready + "-pending", ready + "\">", ready + "\x00", "**Status:** <!--\ncomment\n-->Ready-for-ADR\n", ready + "\n**Status:** Draft", "**Status:**\n## Ready-for-ADR"} {
		if got := workSpecStatus(text); got != "" {
			t.Errorf("%q => %q", text, got)
		}
	}
	for _, text := range []string{"> **Date:** 2026-09-25 · " + ready + "\n\nNo `**Status:**`", "Use a ` to quote.\n\n" + ready + "\n\nSee `x`.", "Text <!-- open\n\n" + ready, "- ```\n  example\n\n" + ready, "1. ```\n   x\n   ```\n\n" + ready, "Example\n    " + ready} {
		if got := workSpecStatus(text); got != "ready-for-adr" {
			t.Errorf("%q => %q", text, got)
		}
	}
}

func TestWorkNextSpecCoverage(t *testing.T) {
	const first = "docs/specs/one.md"
	const second = "docs/specs/two.md"
	const spec = "**Status:** Ready-for-ADR\n\nID | Text | Tag\n---|---|---\nF-1 | one | @spec\nF-2 | two | @retired\n\n### UC1-S2 [@retired] → UC1-S1\n"
	root, listing := workFixture(t, map[string]string{
		first:                        spec,
		second:                       spec,
		"docs/adr/ADR-001-record.md": workRecord("ADR-001: x", "Accepted") + "\n**Spec:** `../specs/one.md`\n**Covers:** F-1\n",
	})
	s := workObserve(root, listing, nil)
	if !slices.Equal(s.Uncovered, []string{second}) || s.Next == nil || s.Next.ID != "adr-write" {
		t.Fatalf("%+v\n%s", s, s.text())
	}
}

func TestWorkNextBatchFrames(t *testing.T) {
	t.Setenv("QUALITY_HARNESS_BATCH_MS", "11")
	dirs := []string{"a", "b", "c", "d", "e", "f", "g"}
	frame := func(i int, dir string, status int, warned bool, out string) string {
		return fmt.Sprintf(`{"i":%d,"dir":%q,"status":%d,"warned":%t,"stdout":%q,"stderr":""}`+"\n", i, dir, status, warned, out)
	}
	result := frame(0, "a", 0, false, "first") + frame(1, "b", 3, false, "second") + frame(2, "c", 1, false, "ignore") + frame(3, "d", 0, true, "warned") + frame(4, "e", 0, false, strings.Repeat("x", (512<<10)-1)) + frame(5, "wrong", 0, false, "ignore") + frame(6, "g", 0, false, "seventh")
	run := func(root string, args []string, in []byte, budget time.Duration, limit int) (int, string, string) {
		if !slices.Equal(args, []string{"--batch"}) || budget != 11*time.Millisecond || limit != 256<<20 || string(in) != `["a","b","c","d","e","f","g"]` {
			t.Fatalf("args=%q budget=%v limit=%d input=%s", args, budget, limit, in)
		}
		return -1, result, "!"
	}
	got := workBatchedAnswers(".", dirs, run)
	if len(got) != 2 || got["a"] != "first" || got["b"] != "second" {
		t.Fatalf("%d valid frames", len(got))
	}
	result = frame(0, "a", 0, false, "first") + strings.TrimSuffix(frame(1, "b", 3, false, "second"), "\n")
	if got := workBatchedAnswers(".", dirs, run); len(got) != 1 || got["a"] != "first" {
		t.Fatalf("truncated=%v", got)
	}
}

func TestWorkNextClaimSyntax(t *testing.T) {
	for _, space := range []string{" ", "\u2003", "\u00a0", "\t"} {
		if !workDoneClaim.MatchString("**status:**" + space + "done") {
			t.Errorf("missed separator %q", space)
		}
	}
	if workDoneClaim.MatchString("**status:**\ndone") {
		t.Error("a claim crossed a paragraph")
	}
	if arg := workShellArg("a/b's task.md"); arg != "'a/b'\\''s task.md'" {
		t.Error(arg)
	}
}

func TestWorkNextArchiveRelativeRoot(t *testing.T) {
	const archived = "archive/ADR-001-old.md"
	const task = "archive/ADR-001-old/tasks/T1.md"
	const readme = "archive/README.md"
	root, listing := workFixture(t, map[string]string{
		archived: workRecord("ADR-001: old", "Accepted"),
		task:     "# Task ADR-001-T1: old\n\n**Status:** done\n",
		readme:   "# ADR Archive\n\n" + archiveLifecycleLine + "\n\n## Retired Records\n\n| ADR | Title | Decision effect |\n|-----|-------|-----------------|\n| [ADR-001](ADR-001-old.md) | Historical | governing |\n",
	})
	t.Chdir(filepath.Dir(root))
	for _, arg := range []string{root, filepath.Base(root)} {
		resolved, asJSON, ok := corpusQueryArgs("work-next", []string{"--json", arg})
		if !ok || !asJSON || !filepath.IsAbs(resolved) {
			t.Fatalf("root=%q asJSON=%v ok=%v", resolved, asJSON, ok)
		}
		state := workObserve(resolved, listing, nil)
		if state.Look != "ok" || state.Accepted != 1 || state.Tasks != 0 || len(state.UnmarkedArchives) != 0 {
			t.Fatal(state.text())
		}
	}
	// The same directory without a lifecycle marker must be treated as live.
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(readme)), []byte("# Notes\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run := func(string, []string, []byte, time.Duration, int) (int, string, string) {
		return 0, `{"ready":[{"path":"archive/ADR-001-old/tasks/T1.md"}]}`, ""
	}
	state := workObserve(root, listing, run)
	if state.Tasks != 1 || !slices.Equal(state.UnmarkedArchives, []string{"archive"}) || !slices.Equal(state.Ready, []string{task}) {
		t.Fatal(state.text())
	}
}

func TestWorkNextAliasesAndDanglingLinks(t *testing.T) {
	const original = "docs/adr/ADR-101-a.md"
	const alias = "docs/adr/ADR-101-link.md"
	root, listing := workFixture(t, map[string]string{original: workRecord("ADR-101: A", "Accepted")})
	if err := os.Symlink(filepath.Base(original), filepath.Join(root, filepath.FromSlash(alias))); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink("missing-directory", filepath.Join(root, "specs")); err != nil {
		t.Fatal(err)
	}
	state := workObserve(root, append(listing, alias), nil)
	if state.Look != "PARTIAL" || state.Next != nil || state.Records != 1 || state.Undecided != 0 || len(state.PartialBecause) != 2 || !strings.Contains(state.text(), "another listed path") || !strings.Contains(state.text(), "a link whose target does not exist") {
		t.Fatalf("%+v\n%s", state, state.text())
	}
}
