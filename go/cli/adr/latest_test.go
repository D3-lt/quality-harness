package adr

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLatestAcceptanceRequiredForHandoff(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(string) string
	}{
		{"regression", "exit 7", func(pass string) string {
			return pass + "\n" + strings.Replace(pass, "exit 0", "exit 7", 1)
		}},
		{"example cannot upgrade legacy evidence", "no exit-0 entry", func(pass string) string {
			legacy, _, _ := strings.Cut(pass, " · acceptance-sha256:")
			return legacy + "\n\n```text\n" + pass + "\n```"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := repo(t)
			accepted(t, 2)
			must(t, adrR("state", "next", "--agent", "a"), 0, "claim")
			claims := claimLines(t, dir)
			p := glob1(t, filepath.Join(dir, "docs/adr/ADR-001-*/tasks/T1-*.md"))
			index := filepath.Join(filepath.Dir(p), "README.md")
			before := readFile(t, index)
			evidence(t, p)
			lines := strings.Split(readFile(t, p), "\n")
			for i, l := range lines {
				if strings.Contains(l, " · exit 0 · ") {
					lines[i] = tc.change(l)
				}
			}
			if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0644); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"status", "set", "ADR-1/T1", "done"}, {"state", "next", "--agent", "a", "--done", "ADR-1/T1"}} {
				r := adrR(args...)
				if r.code != 1 || !strings.Contains(r.err, tc.want) {
					t.Errorf("%v: want %q, got %+v", args, tc.want, r)
				}
				if readFile(t, index) != before || !slices.Equal(claims, claimLines(t, dir)) {
					t.Fatal("failed handoff changed status or claims")
				}
			}
		})
	}
}
