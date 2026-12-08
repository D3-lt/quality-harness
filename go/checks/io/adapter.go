package checksio

// The adapter from go/testlookup to the TestLookup port, and the few helpers of this package the task
// checks (checks/task) need and must not copy.

import (
	"adrlint/corpus"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"adrlint/testlookup"
)

// GoTestLookup answers TestLookup from go/testlookup: the readers of plugin/lib/record.py and plugin/bin/adr-lint, over
// the files World reads. A zero World reads nothing (every file unproven).
type GoTestLookup struct{ World World }

// Lookup answers "title", "body", "enforce" and "view" (see TestLookup).
func (l GoTestLookup) Lookup(in LookupIn) LookupOut {
	suffix := pySuffix(pathName(in.Path))
	js := testlookup.IsJSFamily(suffix)
	py, php, swift, rust := suffix == ".py", suffix == ".php", suffix == ".swift", suffix == ".rs"
	found := func(ok bool) LookupOut {
		if ok {
			return LookupOut{Status: "found"}
		}
		return LookupOut{Status: "missing"}
	}
	switch in.Kind {
	case "view":
		if js {
			return LookupOut{View: l.World.Lookup().JSReading(in.Source, suffix).Masked}
		}
		return LookupOut{View: in.Source}
	case "title":
		return LookupOut{Status: l.World.Lookup().JSTitleExists(in.Source, in.Name, suffix)}
	case "body":
		if js {
			status, _ := l.World.Lookup().JSTestBody(in.Source, in.Name, suffix)
			return LookupOut{Status: status}
		}
		return found(l.World.Lookup().TestBody(testlookup.TestBodyIn{Text: in.Source, Name: in.Name, Python: py, PHP: php, Swift: swift, Rust: rust}).OK)
	case "enforce":
		if js {
			return LookupOut{Status: l.World.Lookup().JSTestLookup(in.Source, in.Name, suffix).Status}
		}
		code := l.World.Lookup().CodeOnly(in.Source, py, swift, rust)
		return found(l.World.Lookup().TestBody(testlookup.TestBodyIn{Text: code, Name: in.Name, Python: py, PHP: php, Swift: swift, Rust: rust}).OK)
	}
	return LookupOut{Status: "unproven"}
}

// universalNewlines is what Python's text-mode read does: CRLF and CR become LF.
func universalNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// readForLock is record._read_file plus _present for one Tests-row file.
func (w World) readForLock(rel string) testlookup.FileRead {
	if w.Env == nil || w.Root == "" {
		return testlookup.FileRead{}
	}
	p := w.abs(rel)
	st, err := w.Env.Stat(corpus.StatIn{Path: p})
	if err != nil {
		return testlookup.FileRead{Present: !isNotExist(err) && !isNotDir(err)}
	}
	if !st.IsRegular {
		return testlookup.FileRead{}
	}
	data, err := w.Env.ReadFile(corpus.ReadFileIn{Path: p})
	if err != nil || !utf8.Valid(data.Data) {
		return testlookup.FileRead{Present: true}
	}
	return testlookup.FileRead{Text: universalNewlines(string(data.Data)), OK: true, Present: true}
}

func isNotDir(err error) bool { return errors.Is(err, syscall.ENOTDIR) }

// declaredCheck is record.declared_check(root).
func (w World) declaredCheck() testlookup.CheckRead {
	unproven := testlookup.CheckRead{Value: "unproven", Has: true}
	if w.Env == nil || w.Root == "" {
		return unproven
	}
	p := w.abs(".quality-harness.json")
	if st, err := w.Env.Stat(corpus.StatIn{Path: p}); err != nil || !st.IsRegular {
		return testlookup.CheckRead{}
	}
	data, err := w.Env.ReadFile(corpus.ReadFileIn{Path: p})
	if err != nil || !utf8.Valid(data.Data) {
		return unproven
	}
	var v any
	if json.Unmarshal(data.Data, &v) != nil {
		return unproven
	}
	m, ok := v.(map[string]any)
	if !ok {
		return testlookup.CheckRead{}
	}
	if s, ok := m["check"].(string); ok && pyStrip(s) != "" {
		return testlookup.CheckRead{Value: pyStrip(s), Has: true}
	}
	return testlookup.CheckRead{}
}

// Snapshot is snapshot_lock(root, tests, hasher).
func (l GoTestLookup) Snapshot(in SnapshotIn) SnapshotOut {
	tests := make([]testlookup.Test, len(in.Tests))
	for i, t := range in.Tests {
		tests[i] = testlookup.Test{Name: t.Name, Rel: t.Rel}
	}
	s := l.World.Lookup().SnapshotLock(testlookup.SnapshotIn{Tests: tests, Hasher: in.Hasher, Read: l.World.readForLock, Check: l.World.declaredCheck()})
	return SnapshotOut{HasCheck: s.Check.Has, Check: s.Check.Value, Bodies: s.Bodies, Unproven: s.Unproven, Hasher: s.Hasher, Unreadable: s.Unreadable}
}

// LegacyDigest is _legacy_digest(root, rel, name, **legacy).
func (l GoTestLookup) LegacyDigest(in LegacyIn) LegacyOut {
	d, ok := l.World.Lookup().LegacyDigest(in.Rel, in.Name, l.World.readForLock(in.Rel), in.Option == "options_as_body", in.Option == "before_regex_masking")
	return LegacyOut{Digest: d, OK: ok}
}

// TaskKey is task_key(path, text): the id a record's index and edges know a task file by.
func TaskKey(name, text string) string { return taskKey(name, text) }

// ClaimedDoneIn: the README text and every task's facts.
type ClaimedDoneIn struct {
	Readme string
	Tasks  []Task
}

// ClaimedDoneIDs is claimed_done_ids(readme_text, infos): the README's done rows, then the tasks that say so.
func ClaimedDoneIDs(in ClaimedDoneIn) []string {
	return claimedDoneIDs(in.Readme, newTaskSet(in.Tasks))
}

// RowIsLockSnapshot is vlog_row_is_lock_snapshot(line).
func RowIsLockSnapshot(line string) bool { return vlogRowIsLockSnapshot(line) }

// ObjectFormat is object_format(root): "sha1", "sha256", or "" when git could not say.
func (w World) ObjectFormat() string { return w.objectFormat() }

// TestsRowRef is tests_row_ref(inf, name, rel).
func TestsRowRef(inf Task, name, rel string) string { return testsRowRef(inf, name, rel) }

// PyRepr is repr() of a str: single quotes unless the text holds one and no double quote.
func PyRepr(s string) string {
	quote := '\''
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == quote || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x7f || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			fmt.Fprintf(&b, `\U%08x`, r)
		}
	}
	b.WriteRune(quote)
	return b.String()
}
