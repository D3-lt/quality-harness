package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

func (v *run) recoverMutant(explicit bool) int {
	root := resolved(v.cwd)
	path := journalPath(root)
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if explicit {
			fmt.Fprintf(v.out, "[adr-verify] no mutant is recorded for %s — nothing to restore.\n", root)
		}
		return 0
	}
	if err != nil || !st.Mode().IsRegular() || !singleLink(path, st) {
		return v.fail("corrupt mutant journal retained at %s: unreadable or not a regular file. Verification is blocked until it is reconciled.", path)
	}
	raw, err := readFile(path)
	var envelope struct {
		Owner   owner           `json:"owner"`
		Version json.RawMessage `json:"version"`
	}
	if err != nil || !utf8.Valid(raw) || json.Unmarshal(raw, &envelope) != nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return v.fail("corrupt mutant journal retained at %s: expected a UTF-8 JSON object. Verification is blocked until it is reconciled.", path)
	}
	if pid := envelope.Owner.PID; pid > 0 && pid != os.Getpid() {
		switch pidState(pid) {
		case living:
			return v.fail("the mutant journal at %s belongs to a live process, pid %d, in this checkout. Recovering it now could restore an adr-verify run's files under its fence and clear its recovery record. Wait for pid %d to end, or end it; recovery then restores the members.", path, pid, pid)
		case unknown:
			if !explicit {
				return v.fail("whether pid %d, which owns the mutant journal at %s, is still running could not be established. Recovering now could restore files under a fence still running. Once you know it has ended, `adr-verify --restore` recovers it.", pid, path)
			}
			fmt.Fprintf(v.out, "[adr-verify] whether pid %d is still running could not be established; recovering because --restore was asked for.\n", pid)
		}
	}
	if envelope.Version == nil {
		return v.recoverLegacy(root, path, raw)
	}
	if string(envelope.Version) != "2" {
		return v.fail("unknown mutant journal version %s retained at %s. Verification is blocked until a compatible tool or person resolves it.", envelope.Version, path)
	}
	var tx transaction
	if err = json.Unmarshal(raw, &tx); err == nil {
		err = tx.validate(root)
	}
	if err != nil {
		return v.fail("corrupt versioned mutant journal retained at %s: %v. Verification is blocked until it is reconciled.", path, err)
	}
	var restored, problems []string
	for _, m := range tx.Members {
		changed, err := recoverMember(root, tx.Phase, m)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", m.Path, err))
		}
		if changed {
			restored = append(restored, m.Path)
		}
	}
	if len(problems) > 0 {
		return v.unresolved(path, tx.Phase+" journal recovery", problems)
	}
	if err := removeRecovered(path, raw); err != nil {
		return v.fail("transaction members are resolved but the journal could not be removed (%v); it remains at %s, so verification is blocked.", err, path)
	}
	what := "all members were already at entry state"
	if len(restored) > 0 {
		what = strings.Join(restored, ", ")
	}
	fmt.Fprintf(v.out, "[adr-verify] RESTORED transaction: %s. The recovery journal is clear.\n", what)
	return 0
}

func removeRecovered(path string, raw []byte) error {
	current, err := readFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, raw) {
		return fmt.Errorf("journal changed during recovery")
	}
	return os.Remove(path)
}

// A malformed member invalidates the entire record. Validate every member
// before attempting any write, even if a target looks immediately recoverable.
func (tx *transaction) validate(root string) error {
	if tx.Version != journalVersion {
		return fmt.Errorf("unsupported journal version")
	}
	if tx.Phase != "baseline" && tx.Phase != "mutant" {
		return fmt.Errorf("phase must be baseline or mutant")
	}
	if pathCase(root) != pathCase(tx.Dir) {
		return fmt.Errorf("recorded cwd does not match this recovery root")
	}
	if len(tx.Members) == 0 {
		return fmt.Errorf("members must be a non-empty list")
	}
	seen := map[string]bool{}
	targets := 0
	for _, m := range tx.Members {
		if (m.Role != "target" && m.Role != "secondary") || m.Path == "" {
			return fmt.Errorf("every member needs a target/secondary role and path")
		}
		if m.Existed == nil {
			return fmt.Errorf("%s: existed must be a boolean", m.Path)
		}
		if !filepath.IsAbs(m.Path) {
			return fmt.Errorf("%s: recorded path is not absolute", m.Path)
		}
		if !under(root, m.Path) {
			return fmt.Errorf("%s: recorded path escapes cwd", m.Path)
		}
		key := pathCase(m.Path)
		if seen[key] {
			return fmt.Errorf("%s: duplicate member", m.Path)
		}
		seen[key] = true
		if *m.Existed != (m.Original != nil) {
			return fmt.Errorf("%s: original bytes do not match existence flag", m.Path)
		}
		if m.Role == "target" {
			targets++
			if !*m.Existed || m.Mutated == nil {
				return fmt.Errorf("target needs original and prospective mutant bytes")
			}
		}
	}
	if targets < 1 {
		return fmt.Errorf("journal must contain at least one target")
	}
	return nil
}

// Live cleanup owns the generator's outputs. Crash recovery has weaker
// evidence: only bytes matching a recorded mutant are safe to overwrite.
func recoverMember(root, phase string, m member) (bool, error) {
	path, err := inspect(root, m.Path)
	if err != nil {
		return false, err
	}
	now, err := readFile(path)
	if *m.Existed && err == nil && bytes.Equal(now, m.Original) || !*m.Existed && os.IsNotExist(err) {
		return false, nil
	}
	switch {
	case phase == "baseline":
		return false, fmt.Errorf("differs from its command-entry state after the clean fence")
	case m.Role == "secondary":
		return false, fmt.Errorf("generated bytes are not known to belong to the killed process")
	case os.IsNotExist(err):
		return false, fmt.Errorf("target is missing")
	case err != nil:
		return false, fmt.Errorf("recovery failed: %w", err)
	case !bytes.Equal(now, m.Mutated):
		return false, fmt.Errorf("target differs from both known source states")
	}
	if err := putMember(root, path, m.Original, false); err != nil {
		return false, fmt.Errorf("recovery failed: %w", err)
	}
	return true, nil
}

type legacyJournal struct {
	File     string `json:"file"`
	Original []byte `json:"original"`
	Mutated  []byte `json:"mutated"`
	Phase    string `json:"phase"`
}

func legacyCandidates(root, named string) []string {
	if filepath.IsAbs(named) {
		// Absolute journals may name a symlink spelling of --cwd (e.g. /tmp
		// on macOS). Only map the root alias, never a link beneath that root.
		if under(root, named) {
			return []string{named}
		}
		for parent := filepath.Dir(named); ; parent = filepath.Dir(parent) {
			if resolved(parent) == root {
				rel, _ := filepath.Rel(parent, named)
				return []string{filepath.Join(root, rel)}
			}
			if filepath.Dir(parent) == parent {
				break
			}
		}
		return []string{named}
	}
	abs, _ := filepath.Abs(named)
	candidates := []string{filepath.Join(root, named), abs}
	parts := strings.Split(filepath.ToSlash(filepath.Clean(named)), "/")
	rootParts := strings.Split(filepath.ToSlash(root), "/")
	for n := 1; n < len(parts) && n <= len(rootParts); n++ {
		if pathCase(strings.Join(parts[:n], "/")) == pathCase(strings.Join(rootParts[len(rootParts)-n:], "/")) {
			candidates = append(candidates, filepath.Join(root, filepath.FromSlash(strings.Join(parts[n:], "/"))))
		}
	}
	return candidates
}

func (v *run) recoverLegacy(root, path string, data []byte) int {
	old := legacyJournal{Phase: "mutant"}
	if err := json.Unmarshal(data, &old); err != nil || old.File == "" || old.Original == nil || old.Mutated == nil || (old.Phase != "baseline" && old.Phase != "mutant") {
		return v.fail("unreadable legacy mutant journal retained at %s: expected a path, original and mutant bytes, and a known phase", path)
	}
	if !filepath.IsAbs(old.File) && slices.Contains(strings.Split(portable(old.File), "/"), "..") {
		return v.unresolved(path, "legacy journal recovery", []string{old.File + ": relative traversal has no safe legacy path identity"})
	}
	seen := map[string]bool{}
	var possible, details []string
	for _, candidate := range legacyCandidates(root, old.File) {
		key := pathCase(candidate)
		if seen[key] {
			continue
		}
		seen[key] = true
		if !under(root, candidate) {
			details = append(details, candidate+": escapes the declared cwd")
			continue
		}
		possible = append(possible, candidate)
		state := "is missing"
		if _, err := inspect(root, candidate); err != nil {
			state = err.Error()
		} else if raw, err := readFile(candidate); err == nil {
			switch {
			case bytes.Equal(raw, old.Original):
				state = "matches the known original"
			case bytes.Equal(raw, old.Mutated):
				state = "matches the known mutant"
			default:
				state = "differs from both known legacy states"
			}
		}
		details = append(details, candidate+": "+state)
	}
	if len(possible) != 1 {
		return v.unresolved(path, "ambiguous legacy journal recovery", details)
	}
	target := possible[0]
	if _, err := inspect(root, target); err != nil {
		return v.unresolved(path, "legacy journal recovery", []string{target + ": " + err.Error()})
	}
	current, err := readFile(target)
	if err != nil {
		return v.unresolved(path, "legacy "+old.Phase+" journal recovery", []string{target + ": missing or unreadable"})
	}
	if !bytes.Equal(current, old.Original) {
		if old.Phase == "baseline" {
			return v.unresolved(path, "legacy baseline journal recovery", []string{target + ": a killed clean fence changed the target before mutation"})
		}
		if !bytes.Equal(current, old.Mutated) {
			fmt.Fprintf(v.out, "[adr-verify] a killed --mutant run left a mutant in %s, but that file has changed since, so nothing was overwritten.\n", target)
			kept := strings.TrimSuffix(path, ".json") + "-original.txt"
			if err := atomicWrite(kept, old.Original, 0600); err == nil {
				fmt.Fprintf(v.out, "[adr-verify] the pre-mutation content is at %s — compare before you commit.\n", kept)
			}
			return v.unresolved(path, "legacy mutant journal recovery", []string{target + ": differs from both known legacy source states"})
		}
		if err := putMember(root, target, old.Original, false); err != nil {
			return v.unresolved(path, "legacy journal recovery", []string{target + ": " + err.Error()})
		}
		fmt.Fprintf(v.out, "[adr-verify] RESTORED %s: a previous --mutant run was killed before it could put the file back. Check nothing was committed in between.\n", target)
	}
	if err := removeRecovered(path, data); err != nil {
		return v.fail("legacy journal retained at %s: %v", path, err)
	}
	return 0
}
