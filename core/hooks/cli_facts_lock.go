package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	testsSection = regexp.MustCompile(`(?i)^##[ \t]+tests`)
	logSection   = regexp.MustCompile(`(?i)^##[ \t]+(verification log|mutation log)`)
)

func factsMention(text, rel string) bool {
	path := strings.ToLower(rel)
	leaf := filepath.Base(path)
	tests := false
	fence := ""
	for _, line := range dcSplitLines(strings.TrimPrefix(text, "\ufeff")) {
		var fenced bool
		fenced, fence = dcFenceStep(line, fence)
		if !fenced {
			switch {
			case testsSection.MatchString(line):
				tests = true
				continue
			case logSection.MatchString(line):
				tests = false
				continue
			}
		}
		if tests {
			shown := strings.ToLower(strings.ReplaceAll(line, `\`, "/"))
			if strings.Contains(shown, path) || ((strings.Contains(shown, "/../") || strings.Contains(shown, "/./")) && strings.Contains(shown, leaf)) {
				return true
			}
		}
	}
	return false
}

// A key represents exactly one invocation. A scoped lock check does not
// satisfy a later full lint, but a full lint already covered its locks.
func factsKey(args []string) string {
	data, _ := json.Marshal(args)
	return string(data)
}
func factsSeen(ledger, key string) bool {
	if ledger == "" {
		return false
	}
	text, ok := factsRead(ledger)
	return ok && strings.Contains("\n"+text, "\n"+key+"\n")
}
func factsRemember(ledger, key string) {
	if ledger == "" {
		return
	}
	if f, err := os.OpenFile(ledger, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		fmt.Fprintln(f, key)
		f.Close()
	}
}

func (f factsDispatch) lint(args []string, scope string) (string, int) {
	key := factsKey(args)
	if os.Getenv("QH_ADR_LINT_DEFER") == "1" || factsSeen(f.pass, key) {
		return "", 0
	}
	if scope != "" {
		args = append(append([]string{"--lock-drift"}, args...), scope)
		if factsSeen(f.pass, factsKey(args)) {
			return "", 0
		}
	}
	text, code := f.gate("adr-lint", args...)
	if code == 0 || code == 1 {
		factsRemember(f.pass, factsKey(args))
	}
	if scope == "" && f.pass != "" {
		if prior, ok := factsRead(f.pass + ".drift"); ok {
			var kept []string
			for line := range strings.SplitSeq(text, "\n") {
				if !strings.Contains("\n"+prior, "\n"+key+"\t"+strings.TrimSpace(line)+"\n") {
					kept = append(kept, line)
				}
			}
			text = strings.Join(kept, "\n")
		}
	}
	return text, code
}

// The signed task table determines what can be locked. Restrict the search
// to those tables so a file listed only as affected cannot fan out to a
// full gate on every record at every commit.
func (f factsDispatch) drift(file string) int {
	if f.edit {
		if os.Getenv("QH_REPORT_LOCK_DEFERRAL") == "1" {
			return 75
		}
		return 0
	}
	root, rel := factsRepo(file)
	if root == "" {
		return 0
	}
	candidates := git(10*time.Second, nil, "-C", root, "grep", "--untracked", "-l", "-z", "-F", "-i", "--threads=1", "--no-textconv", "-e", filepath.Base(rel), "--", "tasks/*.md", "*/tasks/*.md")
	if candidates.err != nil || (candidates.status != 0 && candidates.status != 1) {
		f.unproven("could not search for locks on " + rel)
		return 0
	}
	for task := range strings.SplitSeq(candidates.stdout, "\x00") {
		if task == "" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(task))
		raw, read := factsRead(path)
		if read && !factsMention(raw, rel) {
			continue
		}
		if !read {
			f.unproven(fmt.Sprintf("could not check locks for %s in %s: unreadable task", rel, task))
			continue
		}
		dir := filepath.Dir(path)
		owners := factsOwners(dir, factsRef(raw, factsTaskID))
		if len(owners) != 1 {
			if !taskIndex(path) {
				f.unproven(fmt.Sprintf("could not check locks for %s in %s: found %d owning ADRs", rel, task, len(owners)))
			}
			continue
		}
		if f.pass == "" {
			if scratch, err := os.MkdirTemp("", "qh-lock-"); err == nil {
				defer os.RemoveAll(scratch)
				f.pass = filepath.Join(scratch, "adr")
			}
		}
		args := []string{owners[0], dir}
		text, status := f.lint(args, rel)
		if status > 1 {
			f.unproven(fmt.Sprintf("could not check locks for %s in %s: %s", rel, task, text))
			continue
		}
		for line := range strings.SplitSeq(text, "\n") {
			if !strings.Contains(line, "locked test \x60") {
				continue
			}
			line = strings.TrimSpace(line)
			if f.pass != "" {
				key := factsKey(args) + "\t" + line
				if factsSeen(f.pass+".drift", key) {
					continue
				}
				factsRemember(f.pass+".drift", key)
			}
			fmt.Fprintln(f.errOut, "lock drift:", line)
		}
	}
	return 0
}
