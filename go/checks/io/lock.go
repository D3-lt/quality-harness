package checksio

import (
	"encoding/base64"
	"errors"
	"fmt"

	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/report"
	"syscall"
)

const testHashRequiredFrom = "2026-09-13"

var lockHashers = []int{1, 2, 3}

var jsSuffixes = map[string]bool{".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".ts": true, ".tsx": true, ".mts": true, ".cts": true}

type machineRow struct{ line, date, exit string }

// shaFits is sha_fits(row_sha(line), format).
func shaFits(line, format string) bool {
	fields := strings.Split(pyStrip(line), " · ")
	if len(fields) <= 2 || format != "sha1" || fields[1] == "no-git" {
		return true
	}
	return len(strings.TrimRight(fields[1], "*")) <= 40
}

// objectFormat is object_format(root): sha1, sha256 or "" for could-not-look.
func (w World) objectFormat() string {
	if w.Root == "" {
		return ""
	}
	out, ok := w.git("rev-parse", "--show-object-format")
	answer := pyStrip(out.Stdout)
	if ok && out.Code == 0 && (answer == "sha1" || answer == "sha256") {
		return answer
	}
	return ""
}

// vlogMachineRows is _vlog_machine_rows: each machine row outside a fenced excerpt whose sha fits.
func vlogMachineRows(vlog []string, format string) []machineRow {
	var rows []machineRow
	inFence := false
	var marker byte
	length := 0
	for _, raw := range vlog {
		if !inFence {
			if o := grammar.FenceOpened(grammar.FenceOpenedIn{Line: raw}); o.Opened {
				inFence, marker, length = true, o.Marker, o.Length
				continue
			}
		} else {
			if grammar.FenceCloses(grammar.FenceClosesIn{Line: raw, Marker: marker, Length: length}).Closes {
				inFence = false
			}
			continue
		}
		line := pyStrip(raw)
		if m := machineRe.FindStringSubmatch(line); m != nil && shaFits(line, format) {
			rows = append(rows, machineRow{line, m[machineRe.SubexpIndex("date")], m[machineRe.SubexpIndex("exit")]})
		}
	}
	return rows
}

// rowLock is _row_lock_sha(line): sha, kind, start of the trailing fields; ok=false when none.
func rowLock(line string) (sha, kind string, start int, ok bool) {
	m := rowLockMatch(line)
	if m == nil {
		return "", "", 0, false
	}
	if m[4] >= 0 {
		kind = line[m[4]:m[5]]
	}
	return line[m[2]:m[3]], kind, m[0], true
}

type bodyEntry struct {
	key    [2]string
	digest string
}

type lockMap struct {
	Check    string
	Bodies   []bodyEntry
	Unproven map[[2]string]bool
	Hasher   int
}

func (m *lockMap) body(key [2]string) (string, bool) {
	for _, b := range m.Bodies {
		if b.key == key {
			return b.digest, true
		}
	}
	return "", false
}

// decodePayload is _decode_payload(text); nil is "not a lock".
func decodePayload(text string) *lockMap {
	m := &lockMap{Unproven: map[[2]string]bool{}, Hasher: 1}
	checks := 0
	index := map[[2]string]int{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "\t")
		switch {
		case parts[0] == "check" && len(parts) == 2:
			m.Check, checks = parts[1], checks+1
		case strings.HasPrefix(parts[0], "check@") && len(parts) == 2 && allASCIIDigits(parts[0][6:]):
			h, err := strconv.Atoi(parts[0][6:])
			if err != nil {
				h = 1 << 30
			}
			m.Check, m.Hasher, checks = parts[1], h, checks+1
		case parts[0] == "body" && len(parts) == 4:
			k := [2]string{parts[1], parts[2]}
			if i, ok := index[k]; ok {
				m.Bodies[i].digest = parts[3]
			} else {
				index[k] = len(m.Bodies)
				m.Bodies = append(m.Bodies, bodyEntry{k, parts[3]})
			}
		case parts[0] == "unproven" && len(parts) == 3:
			m.Unproven[[2]string{parts[1], parts[2]}] = true
		}
	}
	if checks != 1 {
		return nil
	}
	return m
}

func allASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func decodeToken(token string) ([]byte, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(token, "="))
	return raw, err == nil
}

// unquote is urllib.parse.unquote: %XX bytes decoded as UTF-8 with replacement, a bad escape kept.
func unquote(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil && isHex(s[i+1]) && isHex(s[i+2]) {
				b = append(b, byte(v))
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return corpus.DecodeReplace(b)
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// lockFromRow is _lock_from_row(line, digest, root): (map, problem, untracked).
func (w World) lockFromRow(line, digest string) (*lockMap, string, bool) {
	line = pyStrip(line)
	if _, _, start, ok := rowLock(line); ok {
		line = line[start:]
	} else {
		line = ""
	}
	if m := lockB64Re.FindStringSubmatch(line); m != nil {
		raw, ok := decodeToken(m[1])
		if !ok {
			return nil, "its inline payload is not base64", false
		}
		if sha256Hex(string(raw)) != digest {
			return nil, "its inline payload does not hash to the row's test-lock-sha256", false
		}
		return decodeLockToken(m[1]), "", false
	}
	named := lockFileRe.FindStringSubmatch(line)
	if named == nil {
		return nil, "", false
	}
	raw := strings.ReplaceAll(named[1], "\\", "/")
	rel := unquote(raw)
	listed := func(flags ...string) (bool, bool) {
		if w.Root == "" {
			return false, false
		}
		// An exact index entry answers both --cached and --cached --others.
		// The file's identity and bytes are still checked below.
		if w.Corpus.IndexedPath(corpus.IndexedPathIn{Root: w.Root, Path: rel}).Proven {
			return true, true
		}
		args := append([]string{"ls-files", "-z"}, flags...)
		args = append(args, "--", rel)
		out, err := w.Env.Git(corpus.GitIn{Dir: w.Root, Args: args, Timeout: 30e9})
		if err != nil || out.Code != 0 {
			return false, false
		}
		for _, p := range strings.Split(out.Stdout, "\x00") {
			if p == rel {
				return true, true
			}
		}
		return false, true
	}
	known, ok := listed("--cached", "--others", "--exclude-standard")
	if !ok {
		return nil, fmt.Sprintf("git could not list its lock file `%s`", rel), false
	}
	if !known && rel != raw {
		rel = raw
		known, ok = listed("--cached", "--others", "--exclude-standard")
		if !ok {
			return nil, fmt.Sprintf("git could not list its lock file `%s`", rel), false
		}
	}
	if !known {
		return nil, fmt.Sprintf("its lock file `%s` is not in the repository (absent, or ignored)", rel), false
	}
	p := w.abs(rel)
	resolved, err := w.Env.Resolve(corpus.ResolveIn{Path: p})
	rootR, err2 := w.Env.Resolve(corpus.ResolveIn{Path: w.Root})
	if err != nil || err2 != nil {
		return nil, fmt.Sprintf("its lock file `%s` could not be resolved (%s)", rel, osReason(firstErr(err, err2))), false
	}
	st, serr := w.Env.Stat(corpus.StatIn{Path: p})
	// Git lists slash paths; Resolve returns a host-native path. Compare the
	// resolved relative spelling so a link cannot substitute another lock.
	actual, relErr := filepath.Rel(rootR.Path, resolved.Path)
	if relErr != nil || !filepath.IsLocal(actual) || filepath.ToSlash(actual) != rel || serr != nil || !st.IsRegular {
		if serr != nil && isNotExist(serr) {
			return nil, fmt.Sprintf("its lock file `%s` could not be resolved (%s)", rel, osReason(serr)), false
		}
		return nil, fmt.Sprintf("its lock file `%s` is a link, or not a regular file inside the repository", rel), false
	}
	data, err := w.Env.ReadFile(corpus.ReadFileIn{Path: p})
	if err != nil {
		return nil, fmt.Sprintf("its lock file `%s` could not be read (%s)", rel, osReason(err)), false
	}
	if sha256Hex(string(data.Data)) != digest {
		return nil, fmt.Sprintf("its lock file `%s` does not hash to the row's test-lock-sha256 (rewritten, line endings included)", rel), false
	}
	if !validUTF8(data.Data) {
		return nil, fmt.Sprintf("its lock file `%s` is not UTF-8", rel), false
	}
	cached, _ := listed("--cached")
	return decodePayload(string(data.Data)), "", !cached
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

func decodeLockToken(token string) *lockMap {
	raw, ok := decodeToken(token)
	if !ok || !validUTF8(raw) {
		return nil
	}
	return decodePayload(string(raw))
}

var (
	lockB64Re  = reMust(`test-lock-b64:([A-Za-z0-9_-]+)`)
	lockFileRe = reMust(` · test-lock-file:([^`, sp, `·]+)`)
)

type recordedLock struct {
	Digest     string
	Map        *lockMap
	Conflict   string
	Recovered  bool
	Kind       string
	FirstCheck string
	HasFirst   bool
	Problem    string
	Untracked  bool
}

// recordedLockOf is _recorded_lock: the lock parsed from the first red row, a recovery lock, or a later relock.
func (w World) recordedLockOf(vlog []string, format string) (date string, rec *recordedLock) {
	rows := vlogMachineRows(vlog, format)
	var firstDate, firstRed string
	haveDate, haveRed := false, false
	var laterRed []string
	type kindRow struct{ sha, line, kind string }
	var kindRows []kindRow
	for _, r := range rows {
		if !haveDate {
			firstDate, haveDate = r.date, true
		}
		sha, kind, _, ok := rowLock(r.line)
		if ok && kind != "" {
			kindRows = append(kindRows, kindRow{sha, r.line, kind})
		}
		if r.exit != "0" {
			if !haveRed {
				firstRed, haveRed = r.line, true
				firstDate = r.date
			} else if ok && kind == "" {
				laterRed = append(laterRed, sha)
			}
		}
	}
	if !haveRed {
		return firstDate, nil
	}
	recovered := false
	var sha, lockLine, kind string
	have := false
	if len(kindRows) > 0 {
		k := kindRows[len(kindRows)-1]
		sha, lockLine, kind, have = k.sha, k.line, k.kind, true
	} else {
		sha, _, _, have = rowLock(firstRed)
		lockLine = firstRed
		if !have {
			past := false
			for _, r := range rows {
				if !past {
					if r.line == firstRed {
						past = true
					}
					continue
				}
				if other, _, _, ok := rowLock(r.line); ok {
					sha, lockLine, recovered, have = other, r.line, true, true
					break
				}
			}
			if !have {
				return firstDate, nil
			}
		}
	}
	parsed, problem, untracked := w.lockFromRow(lockLine, sha)
	rec = &recordedLock{Digest: sha, Map: parsed, Recovered: recovered, Kind: kind, Problem: problem, Untracked: untracked}
	for _, other := range laterRed {
		if other != sha {
			rec.Conflict = other
			break
		}
	}
	if kind != "" {
		for _, r := range rows {
			if first, k, _, ok := rowLock(r.line); ok && k == "" {
				fm, _, _ := w.lockFromRow(r.line, first)
				if fm != nil {
					rec.FirstCheck, rec.HasFirst = fm.Check, true
				}
				break
			}
		}
	}
	return firstDate, rec
}

// LockAdvice is one advice line; Body is set (and Move true) for a relock that moved the check binding.
type LockAdvice struct {
	Msg  string
	Body string
	Move bool
}

// LockFindingsIn is lock_findings' input.
type LockFindingsIn struct {
	World  World
	Lookup TestLookup
	VLog   []string
	Tests  []TestRef
	Label  string
	// OnlyFile (HasOnly) limits the findings to the locked bodies of that repository-relative test file (--lock-drift).
	OnlyFile string
	HasOnly  bool
	// NoAdvice is advise=False: a caller that discards the advice skips the second, newest-hasher reading of
	// JavaScript test files, whose only output is advice (ADR-078). Blocks are the same either way.
	NoAdvice bool
}

// LockFindingsOut: blocking findings and advice.
type LockFindingsOut struct {
	Blocks []string
	Advice []LockAdvice
}

func osReason(err error) string {
	var errno syscall.Errno
	switch {
	case err == nil:
		return "OSError"
	case isNotExist(err):
		return "No such file or directory"
	case errors.As(err, &errno):
		s := errno.Error()
		return strings.ToUpper(s[:1]) + s[1:]
	}
	return err.Error()
}

func (w World) sameFile(a, b string) bool {
	pa, pb := w.abs(a), w.abs(b)
	if _, err := w.Env.Stat(corpus.StatIn{Path: pa}); err != nil {
		return false
	}
	if _, err := w.Env.Stat(corpus.StatIn{Path: pb}); err != nil {
		return false
	}
	ra, e1 := w.Env.Resolve(corpus.ResolveIn{Path: pa})
	rb, e2 := w.Env.Resolve(corpus.ResolveIn{Path: pb})
	return e1 == nil && e2 == nil && ra.Path == rb.Path
}

func plain(blocks []string, advice ...string) LockFindingsOut {
	out := LockFindingsOut{Blocks: blocks}
	for _, a := range advice {
		out.Advice = append(out.Advice, LockAdvice{Msg: a})
	}
	return out
}

// LockFindings is lock_findings (record.py 4298): blocks and advice for a done claim against first-red hashes.
func LockFindings(in LockFindingsIn) LockFindingsOut {
	w := in.World
	prefix := ""
	if in.Label != "" {
		prefix = in.Label + ": "
	}
	// The format affects only overlong object IDs. For all other logs it
	// adds a Git process per task without changing the selected rows.
	format := ""
	for _, line := range in.VLog {
		if !shaFits(line, "sha1") {
			format = w.objectFormat()
			break
		}
	}
	date, recorded := w.recordedLockOf(in.VLog, format)
	if recorded == nil {
		missing := prefix + "marked done but has no first-red test-lock-sha256 — UNPROVEN, not a skip of the lock; frozen at the first red — run adr-verify again so a later row can carry a recovery lock (weaker than first-red)"
		red := false
		for _, r := range vlogMachineRows(in.VLog, format) {
			red = red || r.exit != "0"
		}
		if !red {
			missing = prefix + "marked done but has no first-red test-lock-sha256 — UNPROVEN, not a skip of the lock; the log holds no red row and a green never locks, so a red run is required: set the implementation aside (never the tests), run adr-verify for the red, restore it, then run adr-verify for the green"
		}
		if date == "" || date < testHashRequiredFrom {
			when := "an undated entry"
			if date != "" {
				when = "an entry recorded before " + testHashRequiredFrom
			}
			return plain(nil, missing+" (advisory: "+when+")")
		}
		return plain([]string{missing + " (required from " + testHashRequiredFrom + ")"})
	}
	if recorded.Conflict != "" {
		return plain([]string{fmt.Sprintf("%sa later red row carries a different first-red test-lock-sha256 (%s… vs %s…) — done is refused", prefix, head12(recorded.Conflict), head12(recorded.Digest))})
	}
	if recorded.Map == nil {
		why := ""
		if recorded.Problem != "" {
			why = ": " + recorded.Problem
		}
		return plain([]string{fmt.Sprintf("%sfirst-red test-lock-sha256 is present but the lock map could not be read%s — UNPROVEN", prefix, why)})
	}
	hasher := recorded.Map.Hasher
	known := false
	for _, h := range lockHashers {
		known = known || h == hasher
	}
	if !known {
		return plain([]string{fmt.Sprintf("%sthe lock map was taken by hasher %d, which this reader does not know — UNPROVEN; no body is compared under another hasher", prefix, hasher)})
	}
	tests := make([]TestRef, len(in.Tests))
	for i, t := range in.Tests {
		tests[i] = TestRef{t.Name, strings.ReplaceAll(t.Rel, "\\", "/")}
	}
	if in.HasOnly {
		changed := strings.ReplaceAll(in.OnlyFile, "\\", "/")
		w := in.World
		matches := func(rel string) bool {
			rel = strings.ReplaceAll(rel, "\\", "/")
			if rel == changed || w.sameFile(rel, changed) {
				return true
			}
			if w.Root == "" {
				return false
			}
			a, e1 := w.Env.Resolve(corpus.ResolveIn{Path: w.abs(rel)})
			b, e2 := w.Env.Resolve(corpus.ResolveIn{Path: w.abs(changed)})
			if e1 != nil || e2 != nil {
				return path.Clean(w.abs(rel)) == path.Clean(w.abs(changed))
			}
			return a.Path == b.Path
		}
		paths := map[string]bool{}
		for _, b := range recorded.Map.Bodies {
			paths[b.key[0]] = true
		}
		for _, t := range tests {
			paths[t.Rel] = true
		}
		matching := map[string]bool{}
		for rel := range paths {
			if matches(rel) {
				matching[rel] = true
			}
		}
		var bodies []bodyEntry
		for _, b := range recorded.Map.Bodies {
			if matching[b.key[0]] {
				bodies = append(bodies, b)
			}
		}
		if len(bodies) == 0 {
			return LockFindingsOut{}
		}
		var sel []TestRef
		for _, t := range tests {
			if matching[t.Rel] {
				sel = append(sel, t)
			}
		}
		snap := in.Lookup.Snapshot(SnapshotIn{Tests: sel, Hasher: hasher})
		return LockFindingsOut{Blocks: w.lockedBodyFindings(in.Lookup, prefix, hasher, bodies, snap)}
	}
	current := in.Lookup.Snapshot(SnapshotIn{Tests: tests, Hasher: hasher})
	var blocks []string
	var advice []LockAdvice
	if recorded.Untracked {
		advice = append(advice, LockAdvice{Msg: prefix + "its lock file is not committed yet: commit it with the row, or a clone cannot read this lock (ADR-129)"})
	}
	anyJS := false
	for _, t := range tests {
		anyJS = anyJS || jsSuffixes[strings.ToLower(pySuffix(pathName(t.Rel)))]
	}
	if anyJS && !in.NoAdvice {
		newer := in.Lookup.Snapshot(SnapshotIn{Tests: tests})
		if newer.Hasher > hasher && !sameSnapshot(newer, current) {
			adr := "ADR-083"
			if newer.Hasher == 2 {
				adr = "ADR-078"
			}
			advice = append(advice, LockAdvice{Msg: fmt.Sprintf("%sthis lock was taken by hasher %d, and hasher %d reads its JavaScript test files differently (%s) — `adr-verify --relock` takes a hasher-%d lock once nothing has moved", prefix, hasher, newer.Hasher, adr, newer.Hasher)})
		}
	}
	if recorded.Kind != "" {
		cmd := "adr-verify --relock"
		if recorded.Kind == "replace" {
			cmd = "adr-verify --relock --replace-hashes"
		}
		advice = append(advice, LockAdvice{Msg: fmt.Sprintf("%slock map was taken by `%s` — weaker than first-red", prefix, cmd)})
		if recorded.HasFirst && recorded.FirstCheck != recorded.Map.Check {
			said := func(c string) string {
				switch c {
				case "absent":
					return "no declared check"
				case "unproven":
					return "a check that could not be read"
				}
				return "the check with sha256 " + head12(c) + "…"
			}
			body := fmt.Sprintf("the relock moved the check binding from %s to %s: done rests on the relock, not on a red under the declared check (BACKLOG §390)", said(recorded.FirstCheck), said(recorded.Map.Check))
			advice = append(advice, LockAdvice{Msg: prefix + body, Body: body, Move: true})
		}
	} else if recorded.Recovered {
		advice = append(advice, LockAdvice{Msg: prefix + "first-red lock is recovered from a later row, not the first TDD-red — weaker than first-red evidence"})
	}
	recCheck := recorded.Map.Check
	curHas, curCheck := current.HasCheck, current.Check
	switch {
	case recCheck == "unproven" || (curHas && curCheck == "unproven"):
		blocks = append(blocks, prefix+".quality-harness.json check could not be read — UNPROVEN")
	case recCheck == "absent" && curHas:
		blocks = append(blocks, prefix+".quality-harness.json check was absent at first-red and is now declared — done is refused")
	case recCheck != "absent" && recCheck != "unproven" && !curHas:
		blocks = append(blocks, prefix+".quality-harness.json check was locked and is now absent — done is refused")
	case recCheck != "absent" && recCheck != "unproven" && curHas:
		if recCheck != sha256Hex(curCheck) {
			blocks = append(blocks, prefix+".quality-harness.json check string moved — done is refused")
		}
	}
	toolBlind := len(recorded.Map.Bodies) == 0 && len(recorded.Map.Unproven) > 0
	var unproven [][2]string
	for k := range recorded.Map.Unproven {
		unproven = append(unproven, k)
	}
	sort.Slice(unproven, func(i, j int) bool {
		if unproven[i][0] != unproven[j][0] {
			return unproven[i][0] < unproven[j][0]
		}
		return unproven[i][1] < unproven[j][1]
	})
	for _, key := range unproven {
		rel, name := key[0], key[1]
		if _, has := current.Bodies[[2]string{rel, name}]; toolBlind && has {
			advice = append(advice, LockAdvice{Msg: fmt.Sprintf("%sTests-table `%s`::%s could not be hashed at first red — UNPROVEN; the lock hashed no bodies, so this is not evidence of tampering", prefix, rel, name)})
		} else {
			blocks = append(blocks, fmt.Sprintf("%sTests-table `%s`::%s could not be hashed — UNPROVEN, done is refused; frozen at the first red", prefix, rel, name))
		}
	}
	blocks = append(blocks, w.lockedBodyFindings(in.Lookup, prefix, hasher, recorded.Map.Bodies, current)...)
	return LockFindingsOut{Blocks: blocks, Advice: advice}
}

func head12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func sameSnapshot(a, b SnapshotOut) bool {
	if len(a.Bodies) != len(b.Bodies) || len(a.Unproven) != len(b.Unproven) {
		return false
	}
	for k, v := range a.Bodies {
		if b.Bodies[k] != v {
			return false
		}
	}
	for k := range a.Unproven {
		if !b.Unproven[k] {
			return false
		}
	}
	return true
}

func (w World) lockedBodyFindings(lookup TestLookup, prefix string, hasher int, recorded []bodyEntry, current SnapshotOut) []string {
	var blocks []string
	for _, e := range recorded {
		rel, name := e.key[0], e.key[1]
		now, has := current.Bodies[e.key]
		if !has {
			keys := make([][2]string, 0)
			for k := range current.Bodies {
				keys = append(keys, k)
			}
			sort.Slice(keys, func(i, j int) bool { return keys[i][0]+"\x00"+keys[i][1] < keys[j][0]+"\x00"+keys[j][1] })
			for _, k := range keys {
				if k[1] == name && k[0] != rel && w.sameFile(k[0], rel) {
					now, has = current.Bodies[k], true
					break
				}
			}
		}
		switch {
		case !has && current.Unreadable[rel]:
			blocks = append(blocks, fmt.Sprintf("%slocked test `%s`::%s could not be read — the file is there, but not as UTF-8 text, or not openable by this process — UNPROVEN, done is refused", prefix, rel, name))
		case !has:
			blocks = append(blocks, fmt.Sprintf("%slocked test `%s`::%s vanished — done is refused", prefix, rel, name))
		case now != e.digest:
			// Python's `hasher == 1 and _legacy_digest(...)`: the port is asked only under hasher 1.
			legacy := func(option string) bool {
				if hasher != 1 {
					return false
				}
				lg := lookup.LegacyDigest(LegacyIn{Rel: rel, Name: name, Option: option})
				return lg.OK && lg.Digest == e.digest
			}
			if legacy("options_as_body") {
				blocks = append(blocks, fmt.Sprintf("%slocked test `%s`::%s was locked over its options object (`test(name, {…}, fn)`), never its body (BACKLOG §305): an edit to the test was invisible to that lock — UNPROVEN, done is refused until `adr-verify --relock --replace-hashes` locks the body", prefix, rel, name))
			} else if legacy("before_regex_masking") {
				blocks = append(blocks, fmt.Sprintf("%slocked test `%s`::%s was locked before regex literals were masked, over a span that stopped inside one (BACKLOG §212): that span is unchanged and the rest of the body was never locked — UNPROVEN, done is refused until `adr-verify --relock --replace-hashes` locks the whole body", prefix, rel, name))
			} else {
				blocks = append(blocks, fmt.Sprintf("%slocked test `%s`::%s hash moved — done is refused; once the change to the test is reviewed, `adr-verify --relock --replace-hashes` re-locks it", prefix, rel, name))
			}
		}
	}
	return blocks
}

// ---- check_test_lock ----

// TestLockIn is check_test_lock's input. Record is the repository-relative record path ("" for none).
type TestLockIn struct {
	World    World
	Lookup   TestLookup
	Tasks    []Task
	Readme   string
	Record   string
	OnlyFile string
	HasOnly  bool
	Errors   *report.Findings
}

// TestLockOut returns the collector.
type TestLockOut struct{ Findings *report.Findings }

var archiveLifecycleRe = reMust(`(?m)^\*\*Lifecycle:\*\* Frozen historical ADR records[`, sp, `]*$`)

// recordIsFrozen is record_is_frozen(record, root, tracked): a directory above it holds a tracked README with the
// archive's Lifecycle marker. Without a listing nothing is frozen.
func (w World) recordIsFrozen(record string) bool {
	tracked := w.Corpus.Tracked()
	if !tracked.OK {
		return false
	}
	dir := path.Dir(record)
	for {
		readme := path.Join(dir, "README.md")
		if dir == "." || dir == "" || dir == "/" {
			readme = "README.md"
		}
		if _, ok := tracked.Set[readme]; ok {
			if text, err := w.readText(readme); err == nil && archiveLifecycleRe.MatchString(text) {
				return true
			}
		}
		if dir == "." || dir == "" || dir == "/" {
			return false
		}
		dir = path.Dir(dir)
	}
}

// CheckTestLock is check_test_lock (adr-lint 3097, ADR-050): done is refused when a first-red test-body lock no longer holds.
func CheckTestLock(in TestLockIn) TestLockOut {
	errs := collector(in.Errors)
	tasks := newTaskSet(in.Tasks)
	done := claimedDoneIDs(in.Readme, tasks)
	if len(done) == 0 {
		return TestLockOut{Findings: errs}
	}
	frozen := in.Record != "" && in.World.recordIsFrozen(in.Record)
	type move struct{ label, msg string }
	var order []string
	moves := map[string][]move{}
	for _, tid := range done {
		inf, ok := tasks.get(tid)
		if !ok || inf.Human {
			continue
		}
		label := inf.fileName() + ": " + tid
		out := LockFindings(LockFindingsIn{World: in.World, Lookup: in.Lookup, VLog: inf.VLog, Tests: inf.Tests, Label: label, OnlyFile: in.OnlyFile, HasOnly: in.HasOnly})
		for _, a := range out.Advice {
			pair, has := a.Body, a.Move
			if !has && strings.HasPrefix(a.Msg, label+": ") {
				pair, has = a.Msg[len(label)+2:], true
			}
			if !has {
				errs.Advise(a.Msg)
				continue
			}
			if _, seen := moves[pair]; !seen {
				order = append(order, pair)
			}
			moves[pair] = append(moves[pair], move{label, a.Msg})
		}
		for _, msg := range out.Blocks {
			if frozen {
				errs.Advise("archived record: " + msg + " — history, not a refusal")
			} else {
				errs.AppendEvidence(msg)
			}
		}
	}
	for _, pair := range order {
		ms := moves[pair]
		if len(ms) == 1 {
			errs.Advise(ms[0].msg)
			continue
		}
		var labels []string
		for _, m := range ms {
			labels = append(labels, m.label)
		}
		errs.Advise(strings.Join(labels, ", ") + ": " + pair)
	}
	return TestLockOut{Findings: errs}
}
