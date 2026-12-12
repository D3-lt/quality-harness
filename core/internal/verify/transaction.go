package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const journalVersion = 2

type member struct {
	Role     string `json:"role"`
	Path     string `json:"path"`
	Existed  *bool  `json:"existed"`
	Original []byte `json:"original"`
	Mutated  []byte `json:"mutated"`
}

type owner struct {
	PID int `json:"pid"`
}
type transaction struct {
	Version int      `json:"version"`
	Owner   owner    `json:"owner"`
	Phase   string   `json:"phase"`
	Dir     string   `json:"cwd"`
	Members []member `json:"members"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Plan    string   `json:"plan"`
	Why     string   `json:"why"`
	Cmd     string   `json:"cmd"`
	journal string
}

func journalPath(dir string) string {
	return filepath.Join(dataDir(), "adr-verify-mutant-"+hash(resolved(dir))[:16]+".json")
}
func boolPtr(value bool) *bool { return &value }
func pathCase(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

var drivePrefix = regexp.MustCompile(`^[A-Za-z]:`)

func looksAbsolute(path string) bool {
	return strings.HasPrefix(path, "/") || strings.HasPrefix(path, "\\") || drivePrefix.MatchString(path)
}
func portable(path string) string { return strings.ReplaceAll(path, "\\", "/") }

// Check each component, including the leaf, both before snapshotting and
// before restoring. A generator may have replaced a directory with a link.
func inspect(dir, name string) (string, error) {
	path := from(dir, name)
	rel, err := filepath.Rel(dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return path, fmt.Errorf("escapes the declared cwd %s", dir)
	}
	if rel == "." {
		return path, fmt.Errorf("names the cwd directory rather than a regular file")
	}
	current := dir
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		st, err := os.Lstat(current)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return path, fmt.Errorf("could not be inspected at %s: %w", current, err)
		}
		if linkLike(st) {
			return path, fmt.Errorf("crosses a symlink, junction, or reparse point at %s", current)
		}
		if pathCase(current) != pathCase(path) {
			if !st.IsDir() {
				return path, fmt.Errorf("has a non-directory parent at %s", current)
			}
		} else if !st.Mode().IsRegular() {
			return path, fmt.Errorf("is not a regular file at %s", current)
		} else if !singleLink(current, st) {
			return path, fmt.Errorf("is a hard link or its link count is unproven at %s", current)
		}
	}
	if !under(dir, resolved(path)) {
		return path, fmt.Errorf("resolves outside the declared cwd %s", dir)
	}
	return path, nil
}

func (tx *transaction) secondary(raw string) error {
	if raw == "" {
		return fmt.Errorf("--also-restore needs a non-empty repository-relative file path")
	}
	if looksAbsolute(raw) {
		return fmt.Errorf("--also-restore refuses absolute path %q; name a file relative to --cwd", raw)
	}
	if slices.Contains(strings.Split(portable(raw), "/"), "..") {
		return fmt.Errorf("--also-restore refuses traversal in %q; the transaction cannot leave --cwd", raw)
	}
	relative := filepath.FromSlash(portable(raw))
	if filepath.Clean(relative) == "." {
		return fmt.Errorf("--also-restore %q names --cwd, which is a directory, not a generated file", raw)
	}
	path, err := inspect(tx.Dir, relative)
	if err != nil {
		return fmt.Errorf("--also-restore %q %w", raw, err)
	}
	for _, prior := range tx.Members {
		if sameFile(path, prior.Path) {
			if prior.Role == "target" {
				return fmt.Errorf("--also-restore %q repeats the --mutant target; declare it only once", raw)
			}
			return fmt.Errorf("--also-restore %q duplicates another generated output", raw)
		}
	}
	original, err := readFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("--also-restore could not snapshot %q: %w", raw, err)
	}
	tx.Members = append(tx.Members, member{Role: "secondary", Path: path, Existed: boolPtr(err == nil), Original: original})
	return nil
}
func sameFile(a, b string) bool {
	if pathCase(a) == pathCase(b) {
		return true
	}
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

func (tx *transaction) arm() error {
	if tx.journal == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(tx.journal), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(tx.journal, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(tx)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tx.journal)
	}
	return err
}
func (tx *transaction) advance() error {
	tx.Phase = "mutant"
	if tx.journal == "" {
		return nil
	}
	data, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	return atomicWrite(tx.journal, data, 0600)
}

// Use Root for the write as well as a component check. A concurrently
// replaced parent must not redirect a recovery outside the transaction.
func putMember(dir, path string, data []byte, remove bool) error {
	checked, err := inspect(dir, path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(dir, checked)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if remove {
		err = root.Remove(rel)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if current, err := readFile(checked); err == nil && bytes.Equal(current, data) {
		return nil
	}
	f, err := root.OpenFile(rel, os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err == nil && (!st.Mode().IsRegular() || !singleLink(checked, st)) {
		err = fmt.Errorf("no longer a regular single-link file")
	}
	if err == nil {
		err = f.Truncate(0)
	}
	if err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func (tx *transaction) restore() []string {
	var problems []string
	for _, m := range tx.Members {
		if err := putMember(tx.Dir, m.Path, m.Original, !*m.Existed); err != nil {
			problems = append(problems, fmt.Sprintf("%s: restore failed: %v", m.Path, err))
		}
	}
	return problems
}
func (v *run) unresolved(journal, context string, problems []string) int {
	fmt.Fprintf(v.out, "[adr-verify] UNRESOLVED %s: the transaction could not safely restore:\n", context)
	for _, item := range problems {
		fmt.Fprintln(v.out, "  - "+item)
	}
	where := "the run was isolated, so this checkout holds none of it"
	if journal != "" {
		where = "the journal remains at " + journal
	}
	return v.fail("nothing uncertain was overwritten; %s. Reconcile the named paths before verifying again.", where)
}
