package adrgraph

import (
	"encoding/base64"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"adrlint/testlookup"
)

// Reader reads a repository-relative file; a missing file is an error satisfying errors.Is(err, fs.ErrNotExist).
type Reader func(rel string) (string, error)

// testState is what was observed of one Tests row: found, skipped, missing (no such test), nofile, or unproven.
type testState struct {
	State string
	Why   string
}

var (
	jsSkipOpt  = regexp.MustCompile(`\b(skip|todo)\s*:\s*([^,}]+)`)
	jsSkipHead = regexp.MustCompile(`\.(skip|todo)\s*\(\s*$`)
	goSkipHead = regexp.MustCompile(`^\{\s*t\.(Skip|Skipf|SkipNow)\(`)
	pySkipDeco = regexp.MustCompile(`^\s*@(?:pytest\.mark\.skip|unittest\.skip|pytest\.skip)\b(?:\(|$)`)
	pathLike   = regexp.MustCompile(`^[A-Za-z0-9_.@/-]+\.[A-Za-z0-9]+$`)
	// identName is adr-lint's IDENTIFIER_TEST_NAME: a row outside JavaScript naming anything else is prose about a
	// test, which adr-lint does not look up either (checks/io/testsexist.go).
	identName = regexp.MustCompile(`^[A-Za-z_][\w:.\-]*$`)
	// unconditional is a skip value that holds on every platform: a non-empty string literal or true.
	unconditional = regexp.MustCompile("^(?:true|'[^']+'|\"[^\"]+\"|`[^`]+`)$")
)

func suffix(rel string) string {
	e := path.Ext(rel)
	return strings.ToLower(e)
}

// lookupTest reads one Tests row's file and says whether the test is there and whether it is skipped. It answers
// skipped only for a skip it saw on the test itself: a `{ skip: <value> }` option or `.skip(` head (JavaScript), a
// t.Skip as the first statement (Go), a skip decorator (Python). A skip on an enclosing describe, a conditional
// skip and a language this package does not read are not observed: the first two read as found, the last unproven.
func lookupTest(m *testlookup.Memo, read Reader, row TestRow) testState {
	if !pathLike.MatchString(row.File) {
		return testState{"unproven", "the File cell names no single path"}
	}
	text, err := read(row.File)
	if errors.Is(err, fs.ErrNotExist) {
		return testState{"nofile", row.File + " does not exist"}
	}
	if err != nil {
		return testState{"unproven", "could not read " + row.File + ": " + err.Error()}
	}
	suf := suffix(row.File)
	switch {
	case testlookup.IsJSFamily(suf):
		l := m.JSTestLookup(text, row.Name, suf)
		switch l.Status {
		case "missing":
			return testState{"missing", "no test titled so in " + row.File}
		case "unproven":
			return testState{"unproven", "could not read " + row.File + " as JavaScript"}
		}
		rest := strings.TrimLeft(text[l.After:], " \t\r\n")
		if strings.HasPrefix(rest, "{") {
			if end := strings.IndexByte(rest, '}'); end > 0 {
				for _, o := range jsSkipOpt.FindAllStringSubmatch(rest[:end+1], -1) {
					v := strings.TrimSpace(o[2])
					if unconditional.MatchString(v) {
						return testState{"skipped", o[1] + ": " + v}
					}
				}
			}
		}
		if i := strings.LastIndex(text[:l.After], row.Name); i > 0 {
			before := strings.TrimRight(text[:i], "'\"`")
			if h := jsSkipHead.FindStringSubmatch(before); h != nil {
				return testState{"skipped", "." + h[1] + "("}
			}
		}
		return testState{"found", ""}
	case !identName.MatchString(row.Name):
		return testState{"unproven", "the row names prose, not a definition this reader can find"}
	case path.Base(row.File) == row.Name || strings.TrimSuffix(path.Base(row.File), suf) == row.Name:
		return testState{"unproven", "the row names its own file"}
	case suf == ".go":
		base, _, _ := strings.Cut(row.Name, "/")
		names := m.ExtractTestNames(testlookup.ExtractIn{Text: text, Go: true}).Names
		if !contains(names, base) {
			return testState{"missing", "no Go test " + base + " in " + row.File}
		}
		b := m.TestBody(testlookup.TestBodyIn{Text: text, Name: base})
		if b.OK && goSkipHead.MatchString(b.Body) {
			return testState{"skipped", "t.Skip is its first statement"}
		}
		return testState{"found", ""}
	case suf == ".py":
		py := testlookup.PythonFunctions(testlookup.PyIn{Text: text})
		if !py.Parsed {
			return testState{"unproven", "could not read " + row.File + " as Python"}
		}
		if !contains(py.Names, row.Name) {
			return testState{"missing", "no Python test " + row.Name + " in " + row.File}
		}
		lines := strings.Split(text, "\n")
		def := regexp.MustCompile(`^\s*(?:async\s+)?def\s+` + regexp.QuoteMeta(row.Name) + `\s*\(`)
		for i, ln := range lines {
			if !def.MatchString(ln) {
				continue
			}
			for j := i - 1; j >= 0 && strings.HasPrefix(strings.TrimSpace(lines[j]), "@"); j-- {
				if pySkipDeco.MatchString(lines[j]) {
					return testState{"skipped", strings.TrimSpace(lines[j])}
				}
			}
			break
		}
		return testState{"found", ""}
	}
	return testState{"unproven", "no reader for " + suf + " tests"}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// lock is the map a test lock payload holds: the hasher it was taken with and each (file, test) body digest.
type lock struct {
	Hasher string
	Bodies map[[2]string]string
}

// readLock decodes a Verification Log entry's lock, from its sidecar file or its inline payload (record.py
// decode_lock / _decode_payload). ok false is could-not-read.
func readLock(read Reader, e VEntry) (lock, bool, string) {
	var text string
	switch {
	case e.LockFile != "":
		t, err := read(e.LockFile)
		if err != nil {
			return lock{}, false, "could not read " + e.LockFile + ": " + err.Error()
		}
		text = t
	case e.LockB64 != "":
		raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(e.LockB64, "="))
		if err != nil {
			return lock{}, false, "the inline lock is not base64"
		}
		text = string(raw)
	default:
		return lock{}, false, "the entry names a lock sha and no payload"
	}
	l := lock{Hasher: "1", Bodies: map[[2]string]string{}}
	for _, ln := range strings.Split(text, "\n") {
		p := strings.Split(ln, "\t")
		switch {
		case strings.HasPrefix(p[0], "check@") && len(p) == 2:
			l.Hasher = strings.TrimPrefix(p[0], "check@")
		case p[0] == "body" && len(p) == 4:
			l.Bodies[[2]string{p[1], p[2]}] = p[3]
		}
	}
	return l, true, ""
}
