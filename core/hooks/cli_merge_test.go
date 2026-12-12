package hooks

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestLandingPaths(t *testing.T) {
	tree := t.TempDir()
	data := ":100644 000000 12ac34d 0000000 D\x00old/ADR-123.md\x00:000000 100755 0000000 1234abc A\x00a\nprice's list.cjs\x00:000000 120000 0000000 5678abc A\x00link.sh\x00"
	files, syntax, ok := landingPaths(tree, data)
	if !ok || len(files) != 3 || files[0] != filepath.Join(tree, "old", "ADR-123.md") || !slices.Equal(syntax, []string{filepath.Join(tree, "a\nprice's list.cjs")}) {
		t.Fatalf("%v %q %q", ok, files, syntax)
	}
	for _, bad := range []string{"unknown\x00", data[:len(data)-1], ":100644 100755 12ac34d 1234abc M\x00../other\x00"} {
		if _, _, ok := landingPaths(tree, bad); ok {
			t.Errorf("accepted incomplete or escaping diff: %q", bad)
		}
	}
}
