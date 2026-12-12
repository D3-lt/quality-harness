package hooks

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// Git accepts unique long option prefixes. In particular --on means --only,
// so the options that keep the index must be named in full (ADR-100).
func commitArgsProblem(args []string) string {
	for i := 0; i < len(args); i++ {
		word := args[i]
		switch {
		case word == "--":
			return "a pathspec (`--` and what follows) commits a tree other than the index"
		case strings.HasPrefix(word, "--"):
			name, _, attached := strings.Cut(word, "=")
			base, negative := strings.CutPrefix(name[2:], "no-")
			switch base {
			case "message", "file", "reuse-message", "reedit-message", "template", "author", "date", "fixup", "squash", "cleanup", "trailer":
				if !negative && !attached {
					i++
				}
			case "ahead-behind", "all", "amend", "branch", "dry-run", "edit", "gpg-sign", "long", "null", "porcelain",
				"quiet", "reset-author", "short", "signoff", "status", "untracked-files", "verbose", "allow-empty",
				"allow-empty-message", "post-rewrite", "verify":
			case "patch", "interactive", "only", "include", "pathspec-from-file":
				return fmt.Sprintf("`%s` commits a tree other than the index", name)
			default:
				return fmt.Sprintf("`%s` is not an option --commit recognises; git accepts an abbreviation of another (`--on` is `--only`), so spell each whole", name)
			}
		case strings.HasPrefix(word, "-") && len(word) > 1:
			// -S and -u take an optional attached value, never the next argument.
		letters:
			for j := 1; j < len(word); j++ {
				switch flag := word[j]; flag {
				case 'p', 'o', 'i':
					return fmt.Sprintf("`-%c` commits a tree other than the index", flag)
				case 'S', 'u':
					break letters
				case 'm', 'F', 'C', 'c', 't':
					if j == len(word)-1 {
						i++
					}
					break letters
				}
			}
		default:
			return fmt.Sprintf("`%s` is a pathspec, which commits a tree other than the index", word)
		}
	}
	return ""
}

func (c checkRunner) commit(args []string, runCommit func(Process) ProcessResult) int {
	if c.found.root == "" {
		checkNote("--commit needs a git repository, and this directory is not in one.")
		return 2
	}
	if problem := commitArgsProblem(args); problem != "" {
		checkNote("--commit refused, before any check ran: %s. It commits the index, the tree the check observes.", problem)
		return 2
	}
	if problem := projectConfigProblem(c.root); problem != "" {
		checkNote("--commit refused: %s, so whether this project requires a fastCheck is unknown. Nothing was checked or committed.", problem)
		return 2
	}
	var different []string
	for _, query := range [][]string{{"diff", "--name-only"}, {"ls-files", "--others", "--exclude-standard"}} {
		r := git(30*time.Second, nil, append([]string{"-C", c.root}, query...)...)
		if r.err != nil || r.status != 0 {
			checkNote("--commit could not compare the working tree with the index, so nothing was checked or committed.")
			return 2
		}
		different = append(different, slices.DeleteFunc(strings.Split(r.stdout, "\n"), func(s string) bool { return s == "" })...)
	}
	if len(different) > 0 {
		shown := strings.Join(different[:min(10, len(different))], ", ")
		if len(different) > 10 {
			shown += fmt.Sprintf(", +%d more", len(different)-10)
		}
		checkNote("--commit refused, before any check ran: the working tree differs from the index (%s). The check observes the working tree and the commit takes the index; stage or remove these first.", shown)
		return 2
	}
	commitIndex := func() int {
		r := runCommit(Process{Name: "git", Args: append([]string{"-C", c.root, "commit"}, args...), Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Timeout: checkTimeout()})
		if r.Err != nil {
			checkNote("git commit: %v. Check HEAD before retrying.", r.Err)
			return 1
		}
		if r.Code < 0 {
			return 1
		}
		return r.Code
	}
	if fastCheckCommand(c.root) == "" {
		checkNote("--commit: no fastCheck is declared, so nothing was checked; the full check runs at the pre-merge gate (plugin/scripts/pre-merge-gate.sh).")
		return commitIndex()
	}
	c.fast = true
	prior := fastWritePrefixes(c.root)
	if code := c.run(); code != 0 {
		return code
	}
	// The command, working tree or index may have moved during the check.
	// Re-read the fast ledger with the same unseen-write veto used by the hooks.
	checked := observe(c.root)
	command := fastCheckCommand(c.root)
	// The fast check may have staged different bytes and then restored the
	// worktree. Compare the current index before asking Git to commit it.
	pass, err := latestRecordedPass(c.recordPath(), matchesCheck(command, nil, checked))
	if command == "" || !isTrue(checked.Get("ok")) || !strict(checked.Get("index"), checked.Get("tree")) ||
		err != nil || pass == nil || c.runID == "" || !strict(pass.latest.Get("id"), c.runID) || !pass.coversWrites(c.root, "fastSeen", prior) {
		checkNote("the check exited 0, but the ledger did not certify the tree as it is now (it moved while the check ran, or a write git cannot see came after the pass), so nothing was committed.")
		return 1
	}
	if code := commitIndex(); code != 0 {
		return code
	}
	head := git(30*time.Second, nil, "-C", c.root, "rev-parse", "HEAD^{tree}")
	tree := strings.TrimSpace(head.stdout)
	if head.err != nil || head.status != 0 || tree == "" {
		tree = "(unreadable)"
	}
	if !strict(checked.Get("tree"), tree) {
		checkNote("the commit was made, but its tree %s is not the tree the check ran on (%v): a hook rewrote the index, or something staged while the check ran. That commit was not checked; run qh-check on it.", tree, checked.Get("tree"))
		return 1
	}
	return 0
}
