package main

import (
	"archive/tar"
	"bytes"
	"io"
	"testing"
)

func TestStageRejectsIncompleteOrAmbiguousTrees(t *testing.T) {
	required := []string{".claude-plugin/plugin.json", "scripts/qh-hook.sh", "hooks/hooks.json"}
	makeTar := func(names []string) *bytes.Buffer {
		t.Helper()
		var buf bytes.Buffer
		w := tar.NewWriter(&buf)
		for _, name := range names {
			if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0644, Typeflag: tar.TypeReg, Size: 2}); err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(w, "{}"); err != nil {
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
	for _, name := range []string{"scripts/qh-hook.sh", "../README.md", "skills/../README.md", "skills/test/extra.py", "skills/test\\README.md", "hooks/test.js"} {
		if err := stageArchive(makeTar(append(required, name)), io.Discard); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
