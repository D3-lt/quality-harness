package next

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"adrlint/corpus"
)

func TestCIStatuses(t *testing.T) {
	root := scanRoot(t)
	tasks := scanTask(t, root, "ADR-001-control")
	if got := CI(MainIn{Env: corpus.Real{}, Args: []string{tasks}}); got.Code != 3 {
		t.Fatalf("no task with runnable acceptance: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(tasks, "T1-active.md"), []byte("# T1: Test\n\n## Acceptance\n\n```bash\ntrue\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(root, "ADR-001-control.md")
	noTasks := filepath.Join(root, "ADR-002-other.md")
	if err := os.WriteFile(noTasks, []byte("# ADR-002: other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args         []string
		normal, want int
	}{
		{[]string{record}, 0, 0},
		{[]string{tasks, "--all", "--json"}, 0, 0},
		{[]string{noTasks}, 0, 3},
		{[]string{"--json", noTasks}, 3, 3},
		{[]string{empty}, 1, 3},
		{[]string{filepath.Join(root, "missing")}, 1, 4},
	} {
		in := MainIn{Env: corpus.Real{}, Args: tc.args}
		normal := Main(in)
		ci := CI(in)
		if normal.Code != tc.normal || ci.Code != tc.want || ci.Stdout != normal.Stdout || ci.Stderr != normal.Stderr {
			t.Errorf("%q: direct %+v, CI %+v", tc.args, normal, ci)
		}
	}
	for _, args := range [][]string{nil, {""}, {"--all"}, {"--batch"}, {"--version"}, {"--help"}, {"-h"}, {"-z"}, {"--other", record}, {record, tasks}} {
		if got := CI(MainIn{Env: corpus.Real{}, Args: args}); got.Code != 2 || got.Stderr == "" {
			t.Errorf("%q: want usage, got %+v", args, got)
		}
	}
	if err := os.WriteFile(filepath.Join(tasks, "T2-absent.md"), []byte{0}, 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{tasks, root} {
		in := MainIn{Env: corpus.Real{}, Args: []string{target, "--json"}}
		direct, ci := Main(in), CI(in)
		if direct.Code != 0 || ci.Code != 4 || !strings.Contains(ci.Stdout, "T1-active") || !strings.Contains(ci.Stdout, "T2-absent") {
			t.Errorf("mixed readable and unreadable tasks: direct %d, CI %+v", direct.Code, ci)
		}
	}
}

type ciUnreadable struct {
	corpus.Real
	fail string
}

func (e ciUnreadable) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	if filepath.FromSlash(in.Path) == e.fail {
		return corpus.ReadFileOut{}, fs.ErrPermission
	}
	return e.Real.ReadFile(in)
}

func TestCICouldNotRead(t *testing.T) {
	root := scanRoot(t)
	tasks := scanTask(t, root, "ADR-001-control")
	noTasks := filepath.Join(root, "ADR-002-other.md")
	if err := os.WriteFile(noTasks, []byte("record"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{tasks, noTasks} {
		fail := noTasks
		if target == tasks {
			fail = filepath.Join(tasks, "T1-active.md")
		}
		got := CI(MainIn{Env: ciUnreadable{fail: fail}, Args: []string{target}})
		if got.Code != 4 || got.Stderr == "" {
			t.Errorf("read denied: %+v", got)
		}
	}
}

func (e ciUnreadable) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	if filepath.FromSlash(in.Path) == e.fail {
		return corpus.ListDirOut{}, fs.ErrPermission
	}
	return e.Real.ListDir(in)
}

func TestCIUnlistableRecordParent(t *testing.T) {
	root := scanRoot(t)
	record := filepath.Join(root, "ADR-001.md")
	if err := os.WriteFile(record, []byte("# ADR-001: Gate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args   []string
		legacy int
	}{{[]string{record}, 0}, {[]string{record, "--json"}, 3}} {
		in := MainIn{Env: ciUnreadable{fail: root}, Args: tc.args}
		direct, ci := Main(in), CI(in)
		if direct.Code != tc.legacy || ci.Code != 4 || ci.Stderr == "" || ci.Stdout != "" {
			t.Errorf("unlistable sibling search: direct %d, CI %+v", direct.Code, ci)
		}
	}
}

func TestCIExplicitRecordText(t *testing.T) {
	root := scanRoot(t)
	tasks := scanTask(t, root, "ADR-001-control")
	if err := os.WriteFile(filepath.Join(tasks, "T1-active.md"), []byte("# T1: Test\n\n## Acceptance\n\n```bash\ntrue\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(root, "ADR-001-control.md")
	in := MainIn{Env: corpus.Real{}, Args: []string{record}}
	for _, tc := range []struct {
		body string
		want int
	}{{"# ADR-001: missing status\n", 0}, {"# ADR-001: binary\x00\n", 4}} {
		if err := os.WriteFile(record, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		direct, ci := Main(in), CI(in)
		if direct.Code != 0 || ci.Code != tc.want || ci.Stderr == "" {
			t.Errorf("record %q: direct %d, CI %+v", tc.body, direct.Code, ci)
		}
	}
}

func TestCIIndirectOwnerText(t *testing.T) {
	root := scanRoot(t)
	const name = "ADR-001-control"
	tasks := scanTask(t, root, name)
	if err := os.WriteFile(filepath.Join(tasks, "T1-active.md"), []byte("# T1: Test\n\n## Acceptance\n\n```bash\ntrue\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(root, name+".md")
	for _, tc := range []struct {
		state string
		body  string
		want  int
	}{
		{"accepted", "# ADR-001: Gate\n\n**Status:** Accepted\n", 0},
		{"no status", "# ADR-001: Gate\n", 0},
		{"binary", "# ADR-001: Gate\x00\n", 4},
		{"absent", "", 0},
	} {
		if tc.body == "" {
			if err := os.Remove(record); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(record, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{tasks, root} {
			for _, args := range [][]string{{path}, {path, "--json"}} {
				in := MainIn{Env: corpus.Real{}, Args: args}
				direct, ci := Main(in), CI(in)
				if direct.Code != 0 || ci.Code != tc.want || ci.Stdout == "" || ci.Stdout != direct.Stdout {
					t.Errorf("%s owner %q: direct %d, CI %d, want %d with original report", tc.state, args, direct.Code, ci.Code, tc.want)
				}
				if tc.want == 4 && !strings.Contains(ci.Stderr, "NUL") {
					t.Errorf("%q: missing unreadable owner reason in %q", args, ci.Stderr)
				}
			}
		}
	}
}

type ciOwnerReads struct {
	ciUnreadable
	peer, nested      string
	peerReads, inside int
	parentLists       int
}

func (e *ciOwnerReads) ReadFile(in corpus.ReadFileIn) (corpus.ReadFileOut, error) {
	switch filepath.FromSlash(in.Path) {
	case e.peer:
		e.peerReads++
	case e.nested:
		e.inside++
	}
	return e.ciUnreadable.ReadFile(in)
}

func (e *ciOwnerReads) ListDir(in corpus.ListDirIn) (corpus.ListDirOut, error) {
	if filepath.FromSlash(in.Path) == filepath.Dir(e.peer) {
		e.parentLists++
	}
	return e.ciUnreadable.ListDir(in)
}

func TestCIConventionalOwnerPair(t *testing.T) {
	root := scanRoot(t)
	const name = "ADR-001-control"
	tasks := scanTask(t, root, name)
	dir := filepath.Dir(tasks)
	peer, nested := filepath.Join(root, name+".md"), filepath.Join(dir, name+".md")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(tasks, "T1-active.md"), "# T1: Test\n\n## Acceptance\n\n```bash\ntrue\n```\n")
	const accepted = "# ADR-001: Gate\n\n**Status:** Accepted\n"
	const binary = "# ADR-001: Gate\x00\n"
	write(nested, binary)
	for _, target := range []string{peer, dir, tasks, root} {
		in := MainIn{Env: corpus.Real{}, Args: []string{target, "--json"}}
		normal, ci := Main(in), CI(in)
		if normal.Code != 0 || normal.Stderr != "" || ci.Code != 4 || !strings.Contains(ci.Stderr, "NUL") || ci.Stdout != normal.Stdout {
			t.Errorf("%s: direct %d, CI %d (%q), want 4 and original report", target, normal.Code, ci.Code, ci.Stderr)
		}
	}
	for _, tc := range []struct {
		outer, inner string
		deny         bool
		want         int
	}{
		{binary, accepted, false, 4},
		{accepted, "# ADR-001: Gate\n", false, 0},
		{accepted, "# ADR-001: Gate\n\n**Status:** Proposed\n", false, 0},
		{accepted, accepted, true, 4},
	} {
		write(peer, tc.outer)
		write(nested, tc.inner)
		env := &ciOwnerReads{peer: peer, nested: nested}
		if tc.deny {
			env.fail = nested
		}
		in := MainIn{Env: env, Args: []string{tasks, "--json"}}
		got := CI(in)
		if got.Code != tc.want || !strings.Contains(got.Stdout, "Accepted") || env.peerReads != 1 || env.inside != 1 || env.parentLists != 0 {
			t.Errorf("want %d with first status, got %d (%q), reads %d/%d, fallback listings %d", tc.want, got.Code, got.Stderr, env.peerReads, env.inside, env.parentLists)
		}
	}
	env := &ciOwnerReads{peer: peer, nested: nested}
	if got := CI(MainIn{Env: env, Args: []string{peer}}); got.Code != 0 || env.peerReads != 1 || env.inside != 1 {
		t.Errorf("explicit ADR: exit %d, reads %d/%d", got.Code, env.peerReads, env.inside)
	}
}
