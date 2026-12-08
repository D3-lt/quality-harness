package drift

import (
	"strconv"
	"strings"
	"testing"

	"adrlint/corpus"
)

type kind struct {
	call string // printed name
	file string
	// body is the statement; imports the header the Go file needs.
	imports string
	stmt    string
	clean   string // the same test with the outside wrapped
}

var goKinds = []kind{
	{"time.Sleep", "a_test.go", `"time"`, `time.Sleep(time.Second)`, `clock.Sleep(1)`},
	{"time.Now", "a_test.go", `"time"`, `_ = time.Now()`, `_ = clock.Now()`},
	{"time.After", "a_test.go", `"time"`, `<-time.After(1)`, `<-clock.After(1)`},
	{"time.Tick", "a_test.go", `"time"`, `_ = time.Tick(1)`, `_ = clock.Tick(1)`},
	{"time.NewTimer", "a_test.go", `"time"`, `_ = time.NewTimer(1)`, `_ = clock.NewTimer(1)`},
	{"time.NewTicker", "a_test.go", `"time"`, `_ = time.NewTicker(1)`, `_ = clock.NewTicker(1)`},
	{"net.Listen", "a_test.go", `"net"`, `_, _ = net.Listen("tcp", ":0")`, `_, _ = fakenet.Listen("tcp", ":0")`},
	{"net.DialTimeout", "a_test.go", `"net"`, `_, _ = net.DialTimeout("tcp", "x", 1)`, `_, _ = fakenet.Dial("tcp", "x")`},
	{"net.Dial", "a_test.go", `"net"`, `_, _ = net.Dial("tcp", "x")`, `_, _ = fakenet.Dial("tcp", "x")`},
	{"http.Get", "a_test.go", `"net/http"`, `_, _ = http.Get("http://x")`, `_, _ = client.Get("http://x")`},
	{"http.Post", "a_test.go", `"net/http"`, `_, _ = http.Post("http://x", "", nil)`, `_, _ = client.Post("http://x", "", nil)`},
	{"http.ListenAndServe", "a_test.go", `"net/http"`, `_ = http.ListenAndServe(":0", nil)`, `_ = srv.ListenAndServe()`},
	{"httptest.NewServer", "a_test.go", `"net/http/httptest"`, `_ = httptest.NewServer(nil)`, `_ = httptest.NewRecorder()`},
	{"os.Getenv", "a_test.go", `"os"`, `_ = os.Getenv("X")`, `_ = env.Getenv("X")`},
	{"os.Setenv", "a_test.go", `"os"`, `_ = os.Setenv("X", "1")`, `_ = env.Setenv("X", "1")`},
	{"os.LookupEnv", "a_test.go", `"os"`, `_, _ = os.LookupEnv("X")`, `_, _ = env.LookupEnv("X")`},
	{"t.Setenv", "a_test.go", `"os"`, `t.Setenv("X", "1")`, `t.TempDir()`},
	{"exec.Command", "a_test.go", `"os/exec"`, `_ = exec.Command("ls")`, `_ = runner.Command("ls")`},
}

var jsKinds = []kind{
	{"setTimeout", "a.test.mjs", "", `setTimeout(done, 500)`, `setTimeout(done, 0)`},
	{"setInterval", "a.test.mjs", "", `setInterval(tick, 10)`, `clock.setInterval(tick, 10)`},
	{"Date.now", "a.test.mjs", "", `const t = Date.now()`, `const t = clock.now()`},
	{"new Date()", "a.test.js", "", `const d = new Date()`, `const d = new Date(0)`},
	{"fetch", "a.test.js", "", `await fetch(url)`, `await fake.fetch(url)`},
	{"net.createServer", "a.test.mjs", "", `const s = net.createServer()`, `const s = fakeNet.createServer()`},
	{"http.createServer", "a.test.mjs", "", `const s = http.createServer(h)`, `const s = fakeHttp.createServer(h)`},
	{"child_process", "a.test.mjs", "", `spawnSync('ls')`, `/x/.exec('a')`},
	{"child_process", "b.test.mjs", "", `cp.execSync('ls')`, `re.exec('ls')`},
	{"process.env", "a.test.mjs", "", `const h = process.env.HOME`, `const h = env.HOME`},
}

func source(k kind, stmt, lead, trail string) string {
	if strings.HasSuffix(k.file, ".go") {
		return "package p\n\nimport (\n\t" + k.imports + "\n\t\"testing\"\n)\n\nfunc TestX(t *testing.T) {\n" + lead + "\t" + stmt + trail + "\n}\n"
	}
	return "import test from 'node:test'\ntest('x', async () => {\n" + lead + "  " + stmt + trail + "\n})\n"
}

func scan(t *testing.T, file, src string) StaticOut {
	t.Helper()
	env := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{"/r/" + file: src}})
	out, err := Static(StaticIn{Env: env, Root: "/r"})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryCallKindFlaggedSilencedClean(t *testing.T) {
	for _, k := range append(append([]kind{}, goKinds...), jsKinds...) {
		t.Run(k.call+"/"+k.file, func(t *testing.T) {
			cmt := "// qh-drift: ok the test is about the real thing"
			if strings.HasSuffix(k.file, ".go") {
				cmt = "\t" + cmt + "\n"
			} else {
				cmt = "  " + cmt + "\n"
			}
			flagged := scan(t, k.file, source(k, k.stmt, "", ""))
			if len(flagged.Findings) != 1 || flagged.Findings[0].Call != k.call {
				t.Fatalf("flagged: want one %s, got %+v", k.call, flagged.Findings)
			}
			want := k.file + ":" + itoa(flagged.Findings[0].Line) + ": " + k.call + " " + Advice
			if got := flagged.Findings[0].String(); got != want {
				t.Fatalf("line: %q != %q", got, want)
			}
			prev := scan(t, k.file, source(k, k.stmt, cmt, ""))
			if len(prev.Findings) != 0 || prev.Silenced != 1 {
				t.Fatalf("previous-line escape: %+v silenced=%d", prev.Findings, prev.Silenced)
			}
			same := scan(t, k.file, source(k, k.stmt, "", " // qh-drift: ok why"))
			if len(same.Findings) != 0 || same.Silenced != 1 {
				t.Fatalf("same-line escape: %+v silenced=%d", same.Findings, same.Silenced)
			}
			clean := scan(t, k.file, source(k, k.clean, "", ""))
			if len(clean.Findings) != 0 {
				t.Fatalf("clean: %+v", clean.Findings)
			}
		})
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestEscapeNeedsAWhy(t *testing.T) {
	src := "package p\nimport \"time\"\nfunc TestX() {\n\t// qh-drift: ok\n\ttime.Sleep(1)\n}\n"
	out := scan(t, "a_test.go", src)
	if len(out.Findings) != 1 || out.Silenced != 0 {
		t.Fatalf("an escape without a why must not silence: %+v", out)
	}
}

func TestJSMasksStringsAndCommentsAndFakeTimers(t *testing.T) {
	src := "// fetch(x) Date.now()\nconst s = 'fetch(x) process.env'\nconst u = `a ${Date.now()} fetch(`\n"
	out := scan(t, "a.test.mjs", src)
	if len(out.Findings) != 1 || out.Findings[0].Call != "Date.now" || out.Findings[0].Line != 3 {
		t.Fatalf("only the code inside ${} counts: %+v", out.Findings)
	}
	faked := "test('x', (t) => { t.mock.timers.enable(); setTimeout(f, 5); Date.now() })\n"
	if out := scan(t, "b.test.mjs", faked); len(out.Findings) != 0 {
		t.Fatalf("a file that fakes timers has no clock findings: %+v", out.Findings)
	}
}

func TestGoIgnoresNonTestAndAliasedAndShadowed(t *testing.T) {
	env := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{
		"/r/a.go":                 "package p\nimport \"time\"\nfunc F() { time.Sleep(1) }\n",
		"/r/x/testdata/a_test.go": "package p\nimport \"time\"\nfunc TestX() { time.Sleep(1) }\n",
		"/r/b_test.go":            "package p\nimport tm \"time\"\nfunc TestX() { tm.Sleep(1) }\n",
		"/r/c_test.go":            "package p\nfunc TestX() { time.Sleep(1) }\n", // no import: not the time package
	}})
	out, err := Static(StaticIn{Env: env, Root: "/r"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Findings) != 1 || out.Findings[0].File != "b_test.go" || out.Findings[0].Call != "tm.Sleep" {
		t.Fatalf("%+v", out.Findings)
	}
}

func TestPathsNarrowTheScan(t *testing.T) {
	env := corpus.NewFake(corpus.NewFakeIn{Files: map[string]string{
		"/r/a/a.test.mjs": "fetch(u)\n", "/r/b/b.test.mjs": "fetch(u)\n",
	}})
	out, err := Static(StaticIn{Env: env, Root: "/r", Paths: []string{"a"}})
	if err != nil || len(out.Findings) != 1 || out.Findings[0].File != "a/a.test.mjs" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestEveryTableRowIsExercised(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range goKinds {
		seen[k.call] = true
	}
	for _, c := range goCalls {
		hit := false
		for name := range seen {
			if strings.HasSuffix(name, "."+c.name) || c.prefix && strings.Contains(name, "."+c.name) {
				hit = true
			}
		}
		if !hit {
			t.Errorf("table row %s.%s has no fixture", c.pkg, c.name)
		}
	}
	for _, c := range jsCalls {
		hit := false
		for _, k := range jsKinds {
			hit = hit || k.call == c.name
		}
		if !hit {
			t.Errorf("js row %s has no fixture", c.name)
		}
	}
}
