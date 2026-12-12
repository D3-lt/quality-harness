package testlookup

import (
	"strings"
)

// snapshot_lock, _file_lock_digests and _legacy_digest of record.py (3549-3700), with the file reads handed in.

// Test is one Tests-table row: the test name and the file cell.
type Test struct{ Name, Rel string }

// FileRead is what the caller says about one file: its text when readable as UTF-8, and whether a regular file is there.
type FileRead struct {
	Text    string
	OK      bool
	Present bool
}

// CheckRead is declared_check: Has false is None; Value "unproven" is could-not-read.
type CheckRead struct {
	Value string
	Has   bool
}

type SnapshotIn struct {
	Tests []Test
	// Hasher 0 takes the reading new locks take (3 when JSX changes how a locked file reads, else 2).
	Hasher int
	Read   func(rel string) FileRead
	Check  CheckRead
}

type SnapshotOut struct {
	Check      CheckRead
	Bodies     map[[2]string]string
	Unproven   map[[2]string]bool
	Hasher     int
	Unreadable map[string]bool
}

// suffixOf is Path(rel).suffix, lower-cased (pre-3.14: a leading or trailing dot is no suffix).
func suffixOf(rel string) string {
	name := rel
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		name = rel[i+1:]
	}
	i := strings.LastIndex(name, ".")
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return strings.ToLower(name[i:])
}

func (m *Memo) jsxChangesReading(suffix, source string) bool {
	if !jsxSuf[suffix] {
		return false
	}
	ts := jsTSSuf[suffix]
	a, b := m.LexJS(source, ts, false), m.LexJS(source, ts, true)
	return a.Stop != b.Stop || string(a.Kinds) != string(b.Kinds)
}

type digestEntry struct {
	name   string
	digest string
	ok     bool
}

// fileLockDigests is _file_lock_digests.
type digestKey struct {
	source, suffix string
	hasher         int
}

// fileLockDigests memoises computeFileLockDigests: a function of (text, suffix, hasher) only, asked again by every
// record that cites the file (perf.md change 2). The cached slice is only read.
func (m *Memo) fileLockDigests(source, suffix string, hasher int) []digestEntry {
	if m == nil {
		return m.computeFileLockDigests(source, suffix, hasher)
	}
	return m.digests.get(digestKey{source, suffix, hasher}, func() []digestEntry { return m.computeFileLockDigests(source, suffix, hasher) })
}

func (m *Memo) computeFileLockDigests(source, suffix string, hasher int) []digestEntry {
	if m == nil {
		m = NewMemo()
	}
	python, goL, php := suffix == ".py", suffix == ".go", suffix == ".php"
	rust, shell, swift := suffix == ".rs", suffix == ".sh" || suffix == ".bash", suffix == ".swift"
	jsLike := jsFamily[suffix]
	h := 1
	if jsLike {
		h = hasher
	}
	ts := jsTSSuf[suffix]
	jsx := hasher >= 3 && jsxSuf[suffix]
	if !(python || goL || php || rust || shell || swift) {
		// Read all callbacks in one pass, also for legacy hashes. Version one
		// finds names in the original text but uses its own mask for bodies.
		var inCode func(int) bool
		var masked string
		if h >= 2 {
			l := m.LexJS(source, ts, jsx)
			inCode, masked = l.InCode, l.Masked
		} else {
			masked = m.MaskLockNoncode(source, MaskOpts{JS: true})
		}
		var out []digestEntry
		seen := map[string]bool{}
		for _, c := range iterBddCalls(source, false, inCode) {
			if seen[c.name] {
				continue
			}
			seen[c.name] = true
			body := m.BddCallbackBody(BddIn{Text: source, After: c.after, Masked: masked, HasMasked: true, Options: true, JS: true})
			e := digestEntry{name: c.name}
			if body.OK {
				e.ok, e.digest = true, m.BodyDigest(DigestIn{Body: body.Body, Hasher: h, TS: ts, JSX: jsx})
			}
			out = append(out, e)
		}
		return out
	}
	names := m.ExtractTestNames(ExtractIn{Text: source, Python: python, Go: goL, PHP: php, Rust: rust, Shell: shell, Swift: swift, Hasher: h, TS: ts, JSX: jsx}).Names
	var out []digestEntry
	for _, name := range names {
		body := m.ExtractTestBody(BodyIn{Text: source, Name: name, Python: python, Go: goL, PHP: php, Rust: rust, Shell: shell, Swift: swift, Hasher: h, TS: ts, JSX: jsx})
		e := digestEntry{name: name}
		if body.OK {
			e.ok = true
			e.digest = m.BodyDigest(DigestIn{Body: body.Body, Python: python, PHP: php, Shell: shell, Rust: rust, Swift: swift, Go: goL, Hasher: h, TS: ts, JSX: jsx})
		}
		out = append(out, e)
	}
	return out
}

// SnapshotLock is snapshot_lock.
func (m *Memo) SnapshotLock(in SnapshotIn) SnapshotOut {
	bodies := map[[2]string]string{}
	unproven := map[[2]string]bool{}
	unreadable := map[string]bool{}
	var seen []string
	have := map[string]bool{}
	named := map[[2]string]bool{}
	for _, t := range in.Tests {
		if !have[t.Rel] {
			have[t.Rel] = true
			seen = append(seen, t.Rel)
		}
		named[[2]string{t.Rel, t.Name}] = true
	}
	type file struct {
		rel    string
		source FileRead
	}
	var files []file
	for _, rel := range seen {
		fr := FileRead{}
		if in.Read != nil {
			fr = in.Read(rel)
		}
		if !fr.OK && fr.Present {
			unreadable[rel] = true
		}
		files = append(files, file{rel, fr})
	}
	hasher := in.Hasher
	if hasher == 0 {
		hasher = 2
		for _, f := range files {
			if f.source.OK && m.jsxChangesReading(suffixOf(f.rel), f.source.Text) {
				hasher = 3
				break
			}
		}
	}
	for _, f := range files {
		rel := f.rel
		if !f.source.OK {
			for _, t := range in.Tests {
				if t.Rel == rel {
					unproven[[2]string{rel, t.Name}] = true
				}
			}
			continue
		}
		for _, e := range m.fileLockDigests(f.source.Text, suffixOf(rel), hasher) {
			if !e.ok {
				if named[[2]string{rel, e.name}] {
					unproven[[2]string{rel, e.name}] = true
				}
				continue
			}
			bodies[[2]string{rel, e.name}] = e.digest
		}
		for _, t := range in.Tests {
			if t.Rel == rel {
				if _, ok := bodies[[2]string{rel, t.Name}]; !ok {
					unproven[[2]string{rel, t.Name}] = true
				}
			}
		}
	}
	return SnapshotOut{Check: in.Check, Bodies: bodies, Unproven: unproven, Hasher: hasher, Unreadable: unreadable}
}

// LegacyDigest is _legacy_digest: what an earlier JavaScript extraction hashed; OK false for None.
func (m *Memo) LegacyDigest(rel, name string, read FileRead, optionsAsBody, beforeRegexMasking bool) (string, bool) {
	switch suffixOf(rel) {
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx":
	default:
		return "", false
	}
	if !read.OK {
		return "", false
	}
	body := m.ExtractTestBody(BodyIn{Text: read.Text, Name: name, OptionsAsBody: optionsAsBody, BeforeRegexMasking: beforeRegexMasking})
	if !body.OK {
		return "", false
	}
	return m.BodyDigest(DigestIn{Body: body.Body}), true
}
