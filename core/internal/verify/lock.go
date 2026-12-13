package verify

import (
	"encoding/base64"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar/rows"
)

// The lock belongs to the task's repository, independently of --cwd.
type lockSite struct {
	world   checksio.World
	dir     string
	vlog    []string
	history checksio.LockHistoryOut
}

func (v *run) lockSite() lockSite {
	site := lockSite{}
	parent := filepath.Dir(v.task)
	root := gitRoot(parent)
	if root == "" {
		root = resolved(parent)
	} else {
		root = resolved(root)
		dir := resolved(filepath.Dir(filepath.Dir(parent)))
		if !under(root, dir) {
			dir = root
		}
		site.dir = filepath.Join(dir, "locks")
	}
	site.world = checksio.World{Env: corpus.Real{}, Root: filepath.ToSlash(root)}
	site.vlog, _ = section(v.text, verificationLog)
	site.history = site.world.LockHistory(checksio.LockHistoryIn{VLog: site.vlog})
	return site
}

func (s lockSite) snapshot(text string) ([]checksio.TestRef, checksio.SnapshotOut) {
	tests := checksio.TestsTableRows(checksio.TestsTableRowsIn{Text: text}).Rows
	snap := (checksio.GoTestLookup{World: s.world}).Snapshot(checksio.SnapshotIn{Tests: tests})
	return tests, snap
}

func lockPayload(snap checksio.SnapshotOut) string {
	key := "check"
	if snap.Hasher > 1 {
		key += "@" + strconv.Itoa(snap.Hasher)
	}
	check := "absent"
	if snap.HasCheck {
		check = snap.Check
		if check != "unproven" {
			check = hash(check)
		}
	}
	lines := []string{key + "\t" + check}
	compare := func(a, b [2]string) int { return slices.Compare(a[:], b[:]) }
	for _, pair := range slices.SortedFunc(maps.Keys(snap.Bodies), compare) {
		lines = append(lines, "body\t"+pair[0]+"\t"+pair[1]+"\t"+snap.Bodies[pair])
	}
	for _, pair := range slices.SortedFunc(maps.Keys(snap.Unproven), compare) {
		lines = append(lines, "unproven\t"+pair[0]+"\t"+pair[1])
	}
	return strings.Join(lines, "\n")
}

// Publish complete files only. A partial journal or lock is unreadable, and
// an interrupted rewrite must not destroy the previous recovery record.
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".adr-verify-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(mode.Perm()); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (s lockSite) suffix(snap checksio.SnapshotOut) (string, error) {
	payload := lockPayload(snap)
	digest := hash(payload)
	prefix := " · test-lock-sha256:" + digest
	if s.dir == "" {
		return prefix + " · test-lock-b64:" + base64.RawURLEncoding.EncodeToString([]byte(payload)), nil
	}
	root := filepath.FromSlash(s.world.Root)
	if !under(root, resolved(s.dir)) {
		return "", fmt.Errorf("locks directory outside the repository")
	}
	if err := os.MkdirAll(s.dir, 0755); err != nil {
		return "", err
	}
	attrs := filepath.Join(s.dir, ".gitattributes")
	if f, err := os.OpenFile(attrs, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644); err == nil {
		_, writeErr := f.WriteString("* text eol=lf\n")
		closeErr := f.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if closeErr != nil {
			return "", closeErr
		}
	} else if !os.IsExist(err) {
		return "", err
	}
	path := filepath.Join(s.dir, digest+".lock")
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return "", fmt.Errorf("lock is not a regular file")
	}
	old, err := readFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if string(old) != payload {
		if err := atomicWrite(path, []byte(payload), 0644); err != nil {
			return "", err
		}
	}
	rel, err := filepath.Rel(root, resolved(path))
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("lock outside the repository")
	}
	encoded := strings.NewReplacer("+", "%20", "%2F", "/").Replace(url.QueryEscape(filepath.ToSlash(rel)))
	return prefix + " · test-lock-file:" + encoded, nil
}

func (v *run) lockForRun(code int) (string, error) {
	site := v.lockSite()
	if site.history.HasLock || code == 0 && !site.history.HasRed {
		return "", nil
	}
	_, snap := site.snapshot(v.text)
	return site.suffix(snap)
}

const (
	relockCommand      = "adr-verify --relock"
	replaceLockCommand = relockCommand + " --replace-hashes"
)

func (v *run) relock() int {
	start := time.Now()
	site := v.lockSite()
	if !site.history.HasLock {
		return v.fail("--relock needs a trailing lock already on the Verification Log; an empty log has none. Record first-red with ordinary adr-verify.")
	}
	tests, snap := site.snapshot(v.text)
	unread := map[string]bool{}
	for _, test := range tests {
		if snap.Unreadable[test.Rel] {
			unread["`"+test.Rel+"`"] = true
		}
	}
	if len(unread) > 0 {
		return v.fail("could not read %s — UNPROVEN: the file is there, but not as UTF-8 text, or not openable by this process, so a lock taken now would hash nothing for its tests and leave them unlocked. Make it readable, then relock.", strings.Join(slices.Sorted(maps.Keys(unread)), ", "))
	}
	kind, first := "relock", relockCommand
	if v.opts.has("--replace-hashes") {
		kind = "replace"
		first = replaceLockCommand
	} else {
		check := site.world.CompareRelock(checksio.CompareRelockIn{VLog: site.vlog, Tests: tests, Current: snap})
		if check.Unreadable {
			return v.fail("the recorded lock could not be read — UNPROVEN; default --relock compares before it replaces, so pass --replace-hashes to replace it unread")
		}
		if check.UnknownHasher {
			return v.fail("the recorded lock was taken by hasher %d, which this adr-verify does not know — UNPROVEN; it is never compared under another hasher", check.Hasher)
		}
		if len(check.Moved) > 0 {
			var names []string
			for _, test := range check.Moved {
				names = append(names, "`"+test.Rel+"`::"+test.Name)
			}
			return v.fail("hashed body moved (%s) — default --relock will not replace a recorded hash; pass --replace-hashes to replace recorded hashes", strings.Join(names, ", "))
		}
	}
	suffix, err := site.suffix(snap)
	if err != nil {
		return v.fail("the lock for %s could not be written (%s); no row was recorded", v.name, osReason(err))
	}
	elapsed := time.Since(start).Milliseconds()
	sha := gitSHA(v.cwd)
	entry := fmt.Sprintf("- %s · %s · exit 0 · `%s` · acceptance-sha256:%s · ms:%d%s · test-lock-kind:%s", v.today, sha, first, hash(v.cmd), elapsed, suffix, kind)
	if code := v.checkEntry(entry, sha, rows.Vlog); code != 0 {
		return code
	}
	return v.writeRun(entry, map[string]int64{"lockMs": elapsed})
}
