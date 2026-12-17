package main

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestStageRejectsIncompleteOrAmbiguousTrees(t *testing.T) {
	required := []string{"LICENSE", "NOTICE", "plugin/.claude-plugin/plugin.json", "plugin/scripts/qh-hook.sh", "plugin/hooks/hooks.json"}
	makeTar := func(names []string) *bytes.Buffer {
		t.Helper()
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for _, name := range names {
			data := `{"name":"quality-harness","version":"4.0.0"}`
			if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0644, Typeflag: tar.TypeReg, Size: int64(len(data))}); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, data); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		return &buf
	}
	if err := stageArchive(makeTar(required), io.Discard); err != nil {
		t.Fatal(err)
	}
	for i := range required {
		subset := append([]string{}, required[:i]...)
		if err := stageArchive(makeTar(append(subset, required[i+1:]...)), io.Discard); err == nil {
			t.Errorf("accepted missing %s", required[i])
		}
	}
	for _, name := range []string{"LICENSE", "NOTICE", "plugin/LICENSE", "plugin/NOTICE", "README.md", "plugin/scripts/qh-hook.sh", "plugin/../README.md", "plugin/skills/../README.md", "plugin/skills/test/extra.py", "plugin/skills/test\\README.md", "plugin/hooks/test.js"} {
		if err := stageArchive(makeTar(append(required, name)), io.Discard); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestLocalTreeKeepsPluginPathsInsidePlugin(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("GIT_DIR", filepath.Join(dir, ".git"))
	t.Setenv("GIT_WORK_TREE", dir)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(dir, ".git", "index"))
	for _, name := range []string{"LICENSE", "NOTICE", "plugin/.claude-plugin/plugin.json", "plugin/scripts/qh-hook.sh", "plugin/hooks/hooks.json"} {
		path := filepath.FromSlash(name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-f", "LICENSE", "NOTICE", "plugin"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	for _, name := range []string{"NOTICE", "plugin/hooks/hooks.json"} {
		if err := os.WriteFile(filepath.FromSlash(name), []byte("working "+name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir("core", 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir("core")
	files, err := localTree()
	if err != nil {
		t.Fatal(err)
	}
	if got := string(files["NOTICE"].data); got != "working NOTICE" {
		t.Errorf("local notice = %q, want working bytes", got)
	}
	if got := string(files["hooks/hooks.json"].data); got != "working plugin/hooks/hooks.json" {
		t.Errorf("local hook = %q, want working bytes", got)
	}

	hooks := filepath.Join(dir, "plugin", "hooks")
	if err := os.Rename(hooks, filepath.Join(dir, "private")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "private"), hooks); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := localTree(); err == nil {
		t.Fatal("staged a tracked path redirected outside plugin/")
	}
}
