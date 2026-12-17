package checksio

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestLockSelection(t *testing.T) {
	const green = "- 2026-10-01 · no-git · exit 0 · `go test`"
	const red = "- 2026-10-02 · no-git · exit 1 · `go test`"
	const later = "- 2026-10-03 · no-git · exit 2 · `go test`"
	field := func(payload string) string {
		return " · test-lock-sha256:" + sha256Hex(payload) + " · test-lock-b64:" + base64.RawURLEncoding.EncodeToString([]byte(payload))
	}
	const a = "check@3\tgo test a\n"
	const b = "check@3\tgo test b\n"
	const c = "check@3\tgo test c\n"
	one, two, three := field(a), field(b), field(c)
	relock, replace := two+" · test-lock-kind:relock", three+" · test-lock-kind:replace"
	for _, tc := range []struct {
		name                 string
		rows                 []string
		want, kind, conflict string
		recovered            bool
	}{
		{"no red", []string{green + one, green + relock}, "", "", "", false},
		{"early green cannot recover", []string{green + two, red}, "", "", "", false},
		{"first red", []string{green + two, red + one, later + one}, a, "", "", false},
		{"recover after red", []string{green + three, red, green + one, later + two}, a, "", b, true},
		{"first conflict", []string{red + one, later + two, later + three}, a, "", b, false},
		{"last marked wins", []string{red + one, green + relock, green + replace}, c, "replace", "", false},
		{"relock keeps first command", []string{green + one, red, later + relock}, b, "relock", "", false},
		{"fenced relock ignored", []string{red + one, "~~~", later + relock, "~~~"}, a, "", "", false},
		{"ignore command text", []string{strings.Replace(red, "go test", "echo"+two, 1) + one}, a, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			date, got := (World{}).recordedLockOf(tc.rows, "sha1")
			if tc.want == "" {
				if got != nil {
					t.Fatalf("unexpected lock: %+v", got)
				}
				return
			}
			conflict := ""
			if tc.conflict != "" {
				conflict = sha256Hex(tc.conflict)
			}
			if date != "2026-10-02" || got == nil || got.Map == nil || got.Digest != sha256Hex(tc.want) ||
				got.Recovered != tc.recovered || got.Conflict != conflict || got.Kind != tc.kind || got.Problem != "" {
				t.Fatalf("wrong evidence: date %s, %+v", date, got)
			}
			if got.HasFirst != (tc.kind != "") || got.HasFirst && got.FirstCheck != "go test a" {
				t.Fatalf("wrong original command: %+v", got)
			}
		})
	}
	for _, damaged := range []string{
		field("\xff"),
		strings.Replace(one, sha256Hex(a), sha256Hex(b), 1),
		" · test-lock-sha256:" + sha256Hex(a) + " · test-lock-b64:A",
	} {
		_, got := (World{}).recordedLockOf([]string{red + damaged, later + one}, "sha1")
		if got == nil || got.Map != nil || got.Recovered {
			t.Fatalf("bad first red was replaced by a later lock: %+v", got)
		}
	}
}
