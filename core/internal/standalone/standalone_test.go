package standalone

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, file, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (install, *bytes.Buffer) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "fixture home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("QH_PLUGIN_ROOT", "")
	t.Setenv("CLAUDE_PLUGIN_ROOT", "")
	t.Setenv("CLAUDE_PLUGIN_DATA", "")
	var log bytes.Buffer
	in := install{home: home, out: &log, err: &log}
	in.root = filepath.Join(in.cache(), "2.9.0")
	// A bootstrap launcher is only fed the resolver command. The target gate
	// alone receives the input stream and arguments, even when PATH is empty.
	put(t, filepath.Join(in.root, "bin", "qh"), "#!/bin/sh\n[ \"$1\" = standalone-resolve ] || exit 11\nprintf '%s\\n' \"$RESOLVED\"\n")
	put(t, filepath.Join(in.root, "bin", "qh.cmd"), "@echo off\r\necho %RESOLVED%\r\n")
	put(t, filepath.Join(in.root, "bin", "adr-lint"), "#!/bin/sh\nread -r line\nprintf '%s %s\\n' \"$1\" \"$line\"\nexit 17\n")
	put(t, filepath.Join(in.root, "bin", "adr-lint.cmd"), "@echo off\r\nset /p answer=\r\necho %~1 %answer%\r\nexit /b 17\r\n")
	put(t, filepath.Join(in.root, ".claude-plugin", "plugin.json"), `{"version":"2.9.0"}`)
	t.Setenv("RESOLVED", in.root)
	return in, &log
}

func TestStandaloneResolver(t *testing.T) {
	in, _ := fixture(t)
	next := filepath.Join(in.cache(), "2.10.0")
	put(t, filepath.Join(next, "bin", "qh"), "placeholder")
	put(t, filepath.Join(next, "bin", "qh.cmd"), "placeholder")
	put(t, filepath.Join(in.cache(), "3.0.0", "README"), "incomplete")
	if got := in.resolve(true); got != next {
		t.Fatalf("numeric version: %s", got)
	}
	registry := in.claude("plugins", "installed_plugins.json")
	raw, _ := json.Marshal(map[string]any{"plugins": map[string]any{"quality-harness@quality-harness": []installedPlugin{{in.root, "2.9.0"}}}})
	put(t, registry, string(raw))
	if got := in.resolve(true); got != in.root {
		t.Fatalf("manifest lost to cache: %s", got)
	}
	t.Setenv("CLAUDE_PLUGIN_ROOT", next)
	if got := in.resolve(true); got != next {
		t.Fatalf("active plugin: %s", got)
	}
	t.Setenv("QH_PLUGIN_ROOT", in.root)
	if got := in.resolve(true); got != in.root {
		t.Fatalf("explicit pin: %s", got)
	}
	legacy := filepath.Join(in.cache(), "3.1.0")
	put(t, filepath.Join(legacy, "bin", "adr-lint"), "old script")
	previous, _ := json.Marshal(map[string]any{"plugins": map[string]any{"quality-harness@quality-harness": []installedPlugin{{legacy, "3.1.0"}}}})
	put(t, registry, string(previous))
	t.Setenv("QH_PLUGIN_ROOT", legacy)
	if in.resolve(false) != next || in.resolve(true) != next {
		t.Fatal("pre-native registry or explicit pin selected")
	}
	put(t, registry, "{")
	if got := in.resolve(false); got != next {
		t.Fatalf("bootstrap mistook itself for a pin: %s", got)
	}
	windows := `C:\Users\example`
	bin := windows + `\.CLAUDE\bin`
	cache := windows + `\.claude\plugins\cache\quality-harness\quality-harness\2.9.0\bin`
	if winner, on := pathWinner(windows, bin+";"+cache, true); winner != "standalone" || !on {
		t.Fatal(winner, on)
	}
	if winner, on := pathWinner(windows, cache+";"+strings.ReplaceAll(bin, `\`, "/"), true); winner != "plugin" || !on {
		t.Fatal(winner, on)
	}
}

func TestStandaloneLaunchers(t *testing.T) {
	in, log := fixture(t)
	if code := in.sync(true, false); code != 0 || isDirectory(in.claude("bin")) {
		t.Fatal(log.String())
	}
	if code := in.sync(true, true); code != 0 {
		t.Fatal(log.String())
	}
	if work := in.plan(true); len(work) != 0 {
		t.Fatalf("link plan not idempotent: %+v", work)
	}
	for _, name := range []string{"qh", "qh.cmd", "adr-lint", "adr-lint.cmd"} {
		data := readText(in.claude("bin", name))
		if !marked(data, forwarderMark) || strings.Contains(data, "2.9.0") || strings.Contains(data, "node") || strings.Contains(data, "python") {
			t.Fatalf("bad forwarder %q", data)
		}
		if strings.HasSuffix(name, ".cmd") && strings.Contains(strings.ReplaceAll(data, "\r\n", ""), "\n") {
			t.Fatal("cmd needs CRLF")
		}
	}
	launch := func(want int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, in.claude("bin", "adr-lint"), "two words")
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, os.Getenv("COMSPEC"), "/d", "/c", "call", in.claude("bin", "adr-lint.cmd"), "two words")
		}
		cmd.Stdin = strings.NewReader("message\n")
		b, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != want || want == 17 && strings.TrimSpace(string(b)) != "two words message" {
			t.Fatalf("forwarder exit %v, output %q", err, b)
		}
	}
	if runtime.GOOS != "windows" {
		wrapper := in.claude("bin", "adr-lint")
		if err := os.Chmod(wrapper, 0644); err != nil {
			t.Fatal(err)
		}
		if work := in.plan(true); len(work) != 1 || work[0].target != wrapper {
			t.Fatalf("launcher's execute permission lost without a repair plan: %+v", work)
		}
		if code := in.sync(true, true); code != 0 {
			t.Fatal(log.String())
		}
	}
	t.Setenv("PATH", t.TempDir())
	launch(17)
	legacy := filepath.Join(t.TempDir(), "old")
	put(t, filepath.Join(legacy, "bin", "adr-lint"), "#!/bin/sh\nexit 42\n")
	put(t, filepath.Join(legacy, "bin", "adr-lint.cmd"), "@exit /b 42\r\n")
	t.Setenv("RESOLVED", legacy)
	launch(4)
	t.Setenv("RESOLVED", "")
	launch(4)
	t.Setenv("QH_PLUGIN_ROOT", in.claude())
	launch(4) // the standalone directory must never recurse through itself
	t.Setenv("QH_PLUGIN_ROOT", in.root)
	launch(17)
	if stale := in.notice(); stale != "" {
		t.Fatal(stale)
	}
}

func TestStandaloneSafeReplacement(t *testing.T) {
	in, log := fixture(t)
	personal := in.claude("bin", "adr-lint")
	put(t, personal, "#!/bin/sh\necho mine\n")
	old := in.claude("bin", "qh")
	legacy := "#!/bin/sh\n# quality-harness-forwarder: old\nexit 1\n"
	put(t, old, legacy)
	if notice := in.notice(); !strings.Contains(notice, "adr-lint") || !strings.Contains(notice, "sync-standalone") {
		t.Fatal(notice)
	}
	if code := in.sync(true, true); code != 0 || !strings.Contains(log.String(), "left alone") || readText(personal) != "#!/bin/sh\necho mine\n" {
		t.Fatal(log.String())
	}
	saved, err := filepath.Glob(in.claude(".quality-harness-backup", "*", "bin", "qh"))
	if err != nil || len(saved) != 1 || readText(saved[0]) != legacy || readText(old) == legacy {
		t.Fatal(log.String(), saved, err)
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	var selected entry
	for _, e := range in.plan(true) {
		if e.target == old {
			selected = e
		}
	}
	put(t, old, "concurrent")
	if _, err := in.write(selected, in.claude("backup")); err == nil || readText(old) != "concurrent" {
		t.Fatal("clobbered concurrent change")
	}
}

func TestStandalonePinsAndNonGateCopies(t *testing.T) {
	in, log := fixture(t)
	put(t, filepath.Join(in.root, "templates", "template.md"), "# Template\nnew")
	put(t, filepath.Join(in.root, "skills", "example", "SKILL.md"), "---\nname: example\n---\nnew")
	put(t, filepath.Join(in.root, "scripts", "example.sh"), "#!/bin/sh\necho new")
	personal := in.claude("skills", "example", "SKILL.md")
	put(t, personal, "---\nname: personal\n---\nmine")
	put(t, in.claude("templates", "template.md"), "# Template\nold")
	put(t, in.claude("hooks", "example.sh"), "#!/bin/sh\necho old")
	if code := in.sync(false, true); code != 0 {
		t.Fatal(log.String())
	}
	if !marked(readText(in.claude("bin", "adr-lint")), pinnedMark) {
		t.Fatal("no fixed launcher")
	}
	if !strings.Contains(readText(personal), "mine") || !strings.Contains(readText(in.claude("templates", "template.md")), "new") || !strings.Contains(readText(in.claude("hooks", "example.sh")), "old") {
		t.Fatal(log.String())
	}
	put(t, in.claude("settings.json"), `{"command":"example.sh"}`)
	if code := in.sync(false, true); code != 0 || !strings.Contains(readText(in.claude("hooks", "example.sh")), "old") {
		t.Fatalf("shared interpreter mistaken for a release copy: %s", log.String())
	}
	put(t, filepath.Join(in.cache(), "2.8.0", "scripts", "example.sh"), "#!/bin/sh\necho old")
	if code := in.sync(false, true); code != 0 || !marked(readText(in.claude("hooks", "example.sh")), pinnedMark) {
		t.Fatal(log.String())
	}
}

func TestStandaloneOrphansAndLinks(t *testing.T) {
	in, log := fixture(t)
	put(t, filepath.Join(in.cache(), "2.8.0", "scripts", "retired"), "prior release\n")
	put(t, in.claude("hooks", "retired"), "prior release\n")
	put(t, in.claude("hooks", "unknown"), "unrelated file\n")
	left := in.orphans(in.history())
	if len(left.retired) != 1 || left.unknown != 1 || !strings.Contains(left.retired[0].proof.citation(), "2.8.0") {
		t.Fatal(left)
	}
	if notice := in.notice(); !strings.Contains(notice, "NO LONGER SHIPS") || strings.Contains(notice, "unknown") {
		t.Fatal(notice)
	}
	if runtime.GOOS == "windows" {
		return
	}
	target := filepath.Join(in.home, "personal")
	put(t, target, "mine")
	if err := os.MkdirAll(in.claude("bin"), 0755); err != nil {
		t.Fatal(err)
	}
	link := in.claude("bin", "adr-lint")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if code := in.sync(true, true); code != 0 {
		t.Fatal(log.String())
	}
	if to, err := os.Readlink(link); err != nil || to != target || readText(target) != "mine" {
		t.Fatal("external symlink replaced")
	}
}

func TestStandaloneDoctor(t *testing.T) {
	in, log := fixture(t)
	clone := in.claude("plugins", "marketplaces", "quality-harness", ".git")
	if err := os.MkdirAll(clone, 0755); err != nil {
		t.Fatal(err)
	}
	remote := func(args ...string) (string, error) {
		switch args[2] {
		case "rev-parse":
			return "abc1234", nil
		case "remote":
			return "https://example.invalid/quality-harness.git", nil
		case "ls-remote":
			return "abc1234\trefs/tags/v2.9.0", nil
		}
		return "", errors.New("unexpected command")
	}
	r := in.releaseStatus("2.9.0", remote)
	if !r.looked || !r.tagged {
		t.Fatal(r)
	}
	if code := in.report(in.inventory(), r); code != 0 || !strings.Contains(log.String(), "is a published tag") {
		t.Fatal(log.String())
	}
	if code := in.report(in.inventory(), release{note: "offline"}); code != 2 {
		t.Fatal(log.String())
	}
	if code := in.sync(false, true); code != 0 {
		t.Fatal(log.String())
	}
	if code := in.report(in.inventory(), release{note: "offline"}); code != 1 {
		t.Fatal(log.String())
	}
}
