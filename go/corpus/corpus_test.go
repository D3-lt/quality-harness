package corpus_test

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"adrlint/corpus"
)

// contract is what every Env promises about files; Real and Fake both run it, so the Fake is only
// as faithful as this list says.
func contract(t *testing.T, env corpus.Env, root string) {
	t.Helper()
	p := func(rel string) string { return root + "/" + rel }

	if _, err := env.ReadFile(corpus.ReadFileIn{Path: p("missing.md")}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadFile of a missing file: want ErrNotExist, got %v", err)
	}
	if _, err := env.Stat(corpus.StatIn{Path: p("missing.md")}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Stat of a missing file: want ErrNotExist, got %v", err)
	}
	if err := env.MkdirAll(corpus.MkdirAllIn{Path: p("d/sub")}); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := env.AtomicWrite(corpus.AtomicWriteIn{Path: p("d/note.json"), Data: []byte("one")}); err != nil {
		t.Fatalf("AtomicWrite: %v", err)
	}
	if err := env.AtomicWrite(corpus.AtomicWriteIn{Path: p("d/note.json"), Data: []byte("two")}); err != nil {
		t.Fatalf("AtomicWrite replace: %v", err)
	}
	if err := env.AtomicWrite(corpus.AtomicWriteIn{Path: p("d/b.md"), Data: []byte("b")}); err != nil {
		t.Fatalf("AtomicWrite: %v", err)
	}
	got, err := env.ReadFile(corpus.ReadFileIn{Path: p("d/note.json")})
	if err != nil || string(got.Data) != "two" {
		t.Fatalf("ReadFile after replace: %q, %v", got.Data, err)
	}
	st, err := env.Stat(corpus.StatIn{Path: p("d/note.json")})
	if err != nil || st.Size != 3 || st.IsDir || !st.IsRegular {
		t.Fatalf("Stat of a file: %+v, %v", st, err)
	}
	st, err = env.Stat(corpus.StatIn{Path: p("d")})
	if err != nil || !st.IsDir || st.IsRegular {
		t.Fatalf("Stat of a directory: %+v, %v", st, err)
	}
	list, err := env.ListDir(corpus.ListDirIn{Path: p("d")})
	if err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	want := []corpus.Entry{{Name: "b.md"}, {Name: "note.json"}, {Name: "sub", IsDir: true}}
	if !reflect.DeepEqual(list.Entries, want) {
		t.Fatalf("ListDir: want sorted %v (no temp file left behind), got %v", want, list.Entries)
	}
	if _, err := env.ListDir(corpus.ListDirIn{Path: p("missing")}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ListDir of a missing directory: want ErrNotExist, got %v", err)
	}
	if err := env.AtomicWrite(corpus.AtomicWriteIn{Path: p("no/such/dir/x"), Data: []byte("x")}); err == nil {
		t.Fatal("AtomicWrite into a missing directory must fail")
	}
	res, err := env.Resolve(corpus.ResolveIn{Path: p("d/sub/../b.md")})
	if err != nil || !strings.HasSuffix(res.Path, "/d/b.md") {
		t.Fatalf("Resolve must clean the path: %q, %v", res.Path, err)
	}
	res, err = env.Resolve(corpus.ResolveIn{Path: p("d/not-yet/x.md")})
	if err != nil || !strings.HasSuffix(res.Path, "/d/not-yet/x.md") {
		t.Fatalf("Resolve of a missing path must still answer (non-strict): %q, %v", res.Path, err)
	}
	if err := env.Write(corpus.WriteIn{Stream: corpus.Stdout, Text: ""}); err != nil {
		t.Fatalf("Write: %v", err)
	}
}

func TestFakeFollowsTheEnvContract(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{})
	contract(t, f, "/w")
}

func TestRealFollowsTheEnvContract(t *testing.T) {
	contract(t, corpus.Real{}, t.TempDir())
}

func TestFakeSpecifics(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{
		Files: map[string]string{"/w/a/x.md": "x", "/w/a/y.md": "y"},
		Env:   map[string]string{"HOME": "/home/m", "EMPTY": ""},
		Now:   time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
		Links: map[string]string{"/w/link": "/w/a"},
	})
	if got := f.Getenv(corpus.GetenvIn{Name: "HOME"}); got.Value != "/home/m" || !got.Set {
		t.Fatalf("Getenv HOME: %+v", got)
	}
	if got := f.Getenv(corpus.GetenvIn{Name: "EMPTY"}); got.Value != "" || !got.Set {
		t.Fatalf("Getenv of a set empty variable must say Set: %+v", got)
	}
	if got := f.Getenv(corpus.GetenvIn{Name: "NOPE"}); got.Set {
		t.Fatalf("Getenv of an unset variable: %+v", got)
	}
	if now := f.Now(corpus.NowIn{}).Time; !now.Equal(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("Now: %v", now)
	}
	f.Advance(time.Hour)
	if now := f.Now(corpus.NowIn{}).Time; now.Hour() != 13 {
		t.Fatalf("Advance: %v", now)
	}
	res, err := f.Resolve(corpus.ResolveIn{Path: "/w/link/x.md"})
	if err != nil || res.Path != "/w/a/x.md" {
		t.Fatalf("Resolve through a scripted link: %q, %v", res.Path, err)
	}
	_ = f.Write(corpus.WriteIn{Stream: corpus.Stdout, Text: "out\n"})
	_ = f.Write(corpus.WriteIn{Stream: corpus.Stderr, Text: "err\n"})
	_ = f.Write(corpus.WriteIn{Stream: corpus.Stdout, Text: "more\n"})
	if f.Stdout() != "out\nmore\n" || f.Stderr() != "err\n" {
		t.Fatalf("streams: %q %q", f.Stdout(), f.Stderr())
	}

	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"rev-parse", "--show-toplevel"}, Out: corpus.GitOut{Stdout: "/w\n"}})
	out, err := f.Git(corpus.GitIn{Dir: "/w", Args: []string{"rev-parse", "--show-toplevel"}})
	if err != nil || out.Stdout != "/w\n" || out.Code != 0 {
		t.Fatalf("scripted git: %+v, %v", out, err)
	}
	if _, err := f.Git(corpus.GitIn{Dir: "/w", Args: []string{"status"}}); !errors.Is(err, corpus.ErrUnscripted) {
		t.Fatalf("an unscripted git call must fail loudly, got %v", err)
	}
	if got := f.GitCalls(); !reflect.DeepEqual(got, []string{"rev-parse --show-toplevel", "status"}) {
		t.Fatalf("GitCalls: %v", got)
	}

	f.FailAtomicWrites(true)
	if err := f.AtomicWrite(corpus.AtomicWriteIn{Path: "/w/a/x.md", Data: []byte("new")}); err == nil {
		t.Fatal("a failing write must fail")
	}
	if data, _ := f.ReadFile(corpus.ReadFileIn{Path: "/w/a/x.md"}); string(data.Data) != "x" {
		t.Fatalf("a failed atomic write must leave the old content, got %q", data.Data)
	}
}

func lsFiles(extra ...string) []string {
	return append([]string{"-c", "core.quotePath=false", "ls-files"}, extra...)
}

func TestTrackedIsReadOncePerRunAndShared(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{})
	f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("-z"), Out: corpus.GitOut{Stdout: "b.md\x00a/c.go\x00"}})
	f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("--others", "--exclude-standard", "-z"), Out: corpus.GitOut{Stdout: "new file.md\x00a/c.go\x00"}})
	c := corpus.New(corpus.NewIn{Env: f, Root: "/w"})

	var wg sync.WaitGroup
	outs := make([]corpus.TrackedOut, 16)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outs[i] = c.Tracked()
		}()
	}
	wg.Wait()
	for _, o := range outs {
		if !o.OK || !reflect.DeepEqual(o.Paths, []string{"a/c.go", "b.md", "new file.md"}) {
			t.Fatalf("Tracked: %+v", o)
		}
		if _, in := o.Set["new file.md"]; !in || len(o.Set) != 3 {
			t.Fatalf("Tracked.Set: %+v", o.Set)
		}
	}
	if calls := f.GitCalls(); len(calls) != 2 {
		t.Fatalf("one tracked listing per run is two git calls (tracked, others), got %d: %v", len(calls), calls)
	}
}

func TestTrackedCouldNotLookIsNotEmpty(t *testing.T) {
	for name, script := range map[string]func(f *corpus.Fake){
		"tracked fails": func(f *corpus.Fake) {
			f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("-z"), Out: corpus.GitOut{Code: 128}})
			f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("--others", "--exclude-standard", "-z"), Out: corpus.GitOut{Stdout: "x\x00"}})
		},
		"others fails": func(f *corpus.Fake) {
			f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("-z"), Out: corpus.GitOut{Stdout: "x\x00"}})
			f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("--others", "--exclude-standard", "-z"), Out: corpus.GitOut{Code: 1}})
		},
		"git cannot run": func(f *corpus.Fake) {},
	} {
		f := corpus.NewFake(corpus.NewFakeIn{})
		script(f)
		got := corpus.New(corpus.NewIn{Env: f, Root: "/w"}).Tracked()
		if got.OK || got.Paths != nil || got.Set != nil {
			t.Errorf("%s: a listing git could not give must be OK=false and empty, got %+v", name, got)
		}
	}
	f := corpus.NewFake(corpus.NewFakeIn{})
	f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("-z"), Out: corpus.GitOut{}})
	f.ScriptGit(corpus.ScriptGitIn{Args: lsFiles("--others", "--exclude-standard", "-z"), Out: corpus.GitOut{}})
	if got := corpus.New(corpus.NewIn{Env: f, Root: "/w"}).Tracked(); !got.OK || len(got.Paths) != 0 {
		t.Errorf("an empty tree is an answer, OK=true with no paths: %+v", got)
	}
}

func TestShowHeadAndConfig(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{})
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"show", "HEAD:docs/a.md"}, Out: corpus.GitOut{Stdout: "head text\n"}})
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"show", "HEAD:docs/new.md"}, Out: corpus.GitOut{Code: 128}})
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"config", "--get", "core.hooksPath"}, Out: corpus.GitOut{Stdout: ".githooks\n"}})
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"config", "--get", "user.nope"}, Out: corpus.GitOut{Code: 1}})
	f.ScriptGit(corpus.ScriptGitIn{Args: []string{"config", "--get", "bad.config"}, Out: corpus.GitOut{Code: 128}})
	c := corpus.New(corpus.NewIn{Env: f, Root: "/w"})

	if got := c.ShowHead(corpus.ShowHeadIn{Path: "docs/a.md"}); !got.OK || got.Text != "head text\n" {
		t.Errorf("ShowHead: %+v", got)
	}
	if got := c.ShowHead(corpus.ShowHeadIn{Path: "docs/new.md"}); got.OK {
		t.Errorf("a file HEAD does not hold is OK=false: %+v", got)
	}
	c.ShowHead(corpus.ShowHeadIn{Path: "docs/a.md"})
	shows := 0
	for _, call := range f.GitCalls() {
		if call == "show HEAD:docs/a.md" {
			shows++
		}
	}
	if shows != 1 {
		t.Errorf("a HEAD blob is read once per run and shared, git ran %d times", shows)
	}
	if got := c.ConfigGet(corpus.ConfigGetIn{Key: "core.hooksPath"}); !got.OK || !got.Set || got.Value != ".githooks" {
		t.Errorf("ConfigGet set: %+v", got)
	}
	if got := c.ConfigGet(corpus.ConfigGetIn{Key: "user.nope"}); !got.OK || got.Set {
		t.Errorf("ConfigGet of an unset key is an answer (exit 1): %+v", got)
	}
	if got := c.ConfigGet(corpus.ConfigGetIn{Key: "bad.config"}); got.OK {
		t.Errorf("ConfigGet with git failing is OK=false: %+v", got)
	}
}

func TestReadTextReplacesInvalidUTF8(t *testing.T) {
	f := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{"/w/a.md": "ok \xe2\x82 end"}})
	c := corpus.New(corpus.NewIn{Env: f, Root: "/w"})
	got, err := c.ReadText(corpus.ReadTextIn{Path: "/w/a.md"})
	if err != nil || got.Text != "ok � end" {
		t.Fatalf("ReadText: %q, %v", got.Text, err)
	}
	if _, err := c.ReadText(corpus.ReadTextIn{Path: "/w/none.md"}); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ReadText of a missing file: %v", err)
	}
}

func TestDecodeReplaceMatchesPython(t *testing.T) {
	raw, err := os.ReadFile("testdata/decode.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Hex, Text string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, c := range cases {
		b, _ := hex.DecodeString(c.Hex)
		if got := corpus.DecodeReplace(b); got != c.Text {
			if bad++; bad <= 5 {
				t.Errorf("DecodeReplace(%s) = %q, Python gives %q", c.Hex, got, c.Text)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d byte strings differ from Python", bad, len(cases))
	}
}

func TestRealGitListsTrackedAndOthers(t *testing.T) {
	dir := t.TempDir()
	env := corpus.Real{}
	git := func(args ...string) {
		t.Helper()
		out, err := env.Git(corpus.GitIn{Dir: dir, Args: args})
		if err != nil || out.Code != 0 {
			t.Fatalf("git %v: %+v, %v", args, out, err)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "tracked.md"), []byte("t"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "späce ü.md"), []byte("o"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "tracked.md")
	got := corpus.New(corpus.NewIn{Env: env, Root: dir}).Tracked()
	if !got.OK || !reflect.DeepEqual(got.Paths, []string{"späce ü.md", "tracked.md"}) {
		t.Fatalf("Tracked over a real repository (quotePath off, untracked included): %+v", got)
	}
	if out, err := env.Git(corpus.GitIn{Dir: dir, Args: []string{"show", "HEAD:tracked.md"}}); err != nil || out.Code == 0 {
		t.Fatalf("git show of a path with no HEAD must report a non-zero exit, got %+v, %v", out, err)
	}
}

func TestRealGitTimeoutIsBounded(t *testing.T) {
	// A git that does not return is cut at the call's timeout and reported as an error, never waited for.
	_, err := corpus.Real{}.Git(corpus.GitIn{Dir: t.TempDir(), Args: []string{"hash-object", "--stdin"}, Stdin: strings.Repeat("x", 10), Timeout: time.Nanosecond})
	if err == nil {
		t.Fatal("a one-nanosecond timeout must end in an error")
	}
}
