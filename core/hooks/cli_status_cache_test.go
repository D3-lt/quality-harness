package hooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The two verdicts have equal lengths. Neither the size nor the timestamp
// alone can distinguish two projects sharing one Claude session.
func statusCacheLog(t *testing.T, root, session, event string, at time.Time) string {
	t.Helper()
	file := sessionLogFile(root, session)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	log := stringify(O("event", "session.started", "observation", O("ok", true, "tree", "tree"))) + "\n" +
		stringify(O("event", event, "after", O("tree", "tree"))) + "\n"
	checkPut(t, file, log)
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestStatusCLICacheSeparatesCheckouts(t *testing.T) {
	a := checkFixture(t, `{"check":"test -f marker"}`)
	b := checkFixture(t, `{"check":"test -r marker"}`)
	session := randomUUID()
	defer os.Remove(statuslineCache(session))
	expect := func(root, kind, command string) {
		t.Helper()
		v := statusReading(root, session)
		if !strict(v.Get("kind"), kind) || !strict(v.Get("check"), command) {
			t.Fatalf("status for %s: %v, %v", root, v.Get("kind"), v.Get("check"))
		}
	}
	expect(a, "unknown", "test -f marker")
	expect(b, "unknown", "test -r marker")
	at := time.Unix(1760000000, 0)
	statusCacheLog(t, a, session, "check.passed", at)
	statusCacheLog(t, b, session, "check.failed", at)
	expect(a, "checked", "test -f marker")
	expect(b, "nothing", "test -r marker")

	// A subdirectory shares the worktree log, but has no in-process Git
	// identity answer. Without Git, only a cache hit can recover the check.
	sub := filepath.Join(b, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	expect(sub, "nothing", "test -r marker")
	cold := randomUUID()
	defer os.Remove(statuslineCache(cold))
	if statusReading(sub, cold) != nil || exists(statuslineCache(cold)) {
		t.Fatal("failed Git discovery was cached")
	}
}

func TestStatusCLICacheRapidChanges(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker"}`)
	session := randomUUID()
	defer os.Remove(statuslineCache(session))
	at := time.Unix(1760000000, 0)
	file := statusCacheLog(t, root, session, "check.passed", at)
	if !strict(statusReading(root, session).Get("kind"), "checked") {
		t.Fatal("missing initial pass")
	}
	// Even a write in the same clock tick changes an append-only log's size.
	if err := appendCommandRow(file, O("event", "file.written", "observable", true)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, at, at); err != nil {
		t.Fatal(err)
	}
	if !strict(statusReading(root, session).Get("kind"), "unverified") {
		t.Fatal("append reused a pass")
	}
	statusCacheLog(t, root, session, "check.passed", at)
	if !strict(statusReading(root, session).Get("kind"), "checked") {
		t.Fatal("missing restored pass")
	}
	statusCacheLog(t, root, session, "check.failed", at.Add(500*time.Microsecond))
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModTime().Equal(at) {
		t.Skip("filesystem does not retain sub-millisecond mtimes")
	}
	if !strict(statusReading(root, session).Get("kind"), "nothing") {
		t.Fatal("equal-size rewrite within a millisecond reused a pass")
	}
}

func TestStatusCLICacheRejectsUnreadableLog(t *testing.T) {
	root := checkFixture(t, `{"check":"test -f marker"}`)
	session := randomUUID()
	cache := statuslineCache(session)
	defer os.Remove(cache)
	file := sessionLogFile(root, session)
	if err := os.MkdirAll(file, 0700); err != nil {
		t.Fatal(err)
	}
	expectFailure := func() {
		t.Helper()
		v := statusReading(root, session)
		if !strict(v.Get("kind"), "could-not-look") || exists(cache) {
			t.Fatalf("unreliable observation: %v, cached=%v", v.Get("kind"), exists(cache))
		}
	}
	expectFailure()
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	checkPut(t, file, "{")
	expectFailure()
	checkPut(t, file, `{"event":"session.started","observation":{"ok":false}}`)
	expectFailure()
}
