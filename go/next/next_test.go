package next

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"adrlint/corpus"
)

// testdata/fixture.json holds a small corpus and what plugin/bin/adr-next (Python) printed over it, made by
// `python3 testdata/fixture.py ../../plugin/bin/adr-next <scratch dir>` (paths rewritten to /fx). The Go run over the
// same files in a Fake must print the same bytes and exit the same: the task dict shapes and key order, ensure_ascii
// (an astral rune in a title), a foreign pointer, a sign-off stop, a terminal Status, Blocked-on, a copied task.
func TestMainMatchesPython(t *testing.T) {
	data, err := os.ReadFile("testdata/fixture.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Files map[string]string
		Cases []struct {
			Args           []string
			Stdout, Stderr string
			Code           int
		}
	}
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Cases) == 0 {
		t.Fatal("fixture holds no cases")
	}
	for _, c := range fx.Cases {
		env := corpus.NewFake(corpus.NewFakeIn{Files: fx.Files, Now: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)})
		got := Main(MainIn{Env: env, Args: c.Args})
		if got.Stdout != c.Stdout || got.Stderr != c.Stderr || got.Code != c.Code {
			t.Errorf("adr-next %s:\n--- go (exit %d)\n%s%s\n--- python (exit %d)\n%s%s", strings.Join(c.Args, " "),
				got.Code, got.Stdout, got.Stderr, c.Code, c.Stdout, c.Stderr)
		}
	}
}

// The argv contract: --batch alone, its input, an unknown flag, --help beside one, and no target.
func TestArgvContract(t *testing.T) {
	env := corpus.NewFake(corpus.NewFakeIn{})
	cases := []struct {
		args     []string
		stdin    string
		code     int
		out, err string
	}{
		{args: []string{"--batch", "x"}, code: 1, err: "adr-next: --batch takes no other argument; the directories are a JSON array on standard input.\n"},
		{args: []string{"--batch"}, stdin: `{"a": 1}`, code: 1, err: "adr-next: --batch reads a JSON array of directory strings, as UTF-8, on standard input.\n"},
		{args: []string{"--batch"}, stdin: `["/nope"]`, code: 0,
			out: `{"i": 0, "dir": "/nope", "status": 1, "warned": false, "stdout": "", "stderr": "adr-next: no such file or directory: /nope\n"}` + "\n"},
		{args: []string{"x", "--jsonn"}, code: 1, err: "unknown option: --jsonn\n"},
		{args: []string{"--jsonn", "-h"}, code: 0, out: doc + "\n"},
		{args: []string{}, code: 1, err: "Usage: adr-next <ADR.md | record-dir | tasks-dir | corpus-root> [--all] [--json]\n       adr-next --batch        (a JSON array of directory strings on standard input)\n"},
	}
	for _, c := range cases {
		got := Main(MainIn{Env: env, Args: c.args, Stdin: strings.NewReader(c.stdin)})
		if got.Code != c.code || got.Stdout != c.out || got.Stderr != c.err {
			t.Errorf("adr-next %q: exit %d, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q", c.args, got.Code, got.Stdout, got.Stderr, c.code, c.out, c.err)
		}
	}
}
