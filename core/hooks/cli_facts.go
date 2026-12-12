package hooks

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type factsDispatch struct {
	check       func(string, []string, io.Writer) int
	out, errOut io.Writer
	edit        bool
	pass        string
}

// RunFactsCLI receives a gate runner so that the edit process can call the
// native gates directly and share the outer hook's execution deadline.
func RunFactsCLI(args []string, check func(string, []string, io.Writer) int) int {
	return runFacts(args, check, os.Stdout, os.Stderr)
}

func (f factsDispatch) unproven(reason string) {
	w := f.errOut
	if f.edit {
		w = f.out
	}
	fmt.Fprintln(w, "UNPROVEN:", reason)
}
func (f factsDispatch) gate(name string, args ...string) (string, int) {
	var text strings.Builder
	code := f.check(name, args, &text)
	return strings.TrimRight(text.String(), "\r\n"), code
}
func (f factsDispatch) report(name, file, text string, code int) {
	if code == 0 {
		return
	}
	unrun := 2
	if name == "spec-verify --draft" {
		unrun = 4
	}
	if code == unrun {
		reason, _, _ := strings.Cut(text, "\n")
		for line := range strings.SplitSeq(text, "\n") {
			if strings.Contains(line, "could not run") {
				reason = line
				break
			}
		}
		f.unproven(fmt.Sprintf("%s could not run (exit %d): %s", name, code, reason))
		return
	}
	if name == "adr-lint" && code == 3 {
		reason := "it said nothing"
		for line := range strings.SplitSeq(text, "\n") {
			if _, suffix, ok := strings.Cut(line, "unproven:"); ok && strings.TrimSpace(suffix) != "" {
				reason = strings.TrimSpace(suffix)
				break
			}
		}
		f.unproven("adr-lint could not decide (exit 3): " + reason)
		return
	}
	if f.edit {
		fmt.Fprintf(f.out, "%s is not satisfied yet for %s.\n\n%s\n\nFix it now while it is small, or note why it stands. Nothing is blocked — this is what the gate sees, not a refusal.\n", name, file, text)
	} else {
		fmt.Fprintf(f.errOut, "%s is not satisfied for %s:\n\n%s\n\nFix the artifact, not the gate.\n", name, file, text)
	}
}

func runFacts(args []string, check func(string, []string, io.Writer) int, out, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "" {
		return 0
	}
	original := args[0]
	file, err := filepath.Abs(original)
	if err != nil {
		fmt.Fprintln(stderr, "UNPROVEN: could not classify", original)
		return 0
	}
	base := strings.ToLower(filepath.Base(file))
	dir := filepath.Dir(file)
	if strings.HasSuffix(base, "-template.md") || filepath.Base(dir) == "templates" {
		return 0
	}
	boundary := ""
	if len(args) > 1 {
		boundary = args[1]
	}
	f := factsDispatch{check: check, out: out, errOut: stderr, edit: boundary == "PostToolUse"}
	if !f.edit {
		f.pass = os.Getenv("QUALITY_HARNESS_ADR_LEDGER")
	}
	catalog := factsCatalog(file)
	wasFile := len(args) > 3 && args[3] == "file"
	info, statErr := os.Stat(file)
	present := statErr == nil && info.Mode().IsRegular()
	if catalog == "" {
		if len(args) > 2 {
			catalog = args[2]
		}
		if len(args) <= 2 || !present && len(args) <= 3 {
			if h := archiveHistory(context.Background(), []string{file}, nowMs()+10000)[file]; h != nil {
				if len(args) <= 2 {
					catalog = h.catalog
				}
				if h.wasFile != nil {
					wasFile = *h.wasFile
				}
			}
		}
	}
	if catalog != "" {
		text, code := f.gate("adr-retire-check", catalog)
		f.report("adr-retire-check", original, text, code)
		return 0
	}
	route, ref := "", ""
	if !present {
		if os.IsNotExist(statErr) && strings.HasSuffix(base, ".md") {
			plain, formerRef := formerMarkdown(file)
			if plain {
				return 0
			}
			if formerRef != "" {
				route, ref = "task", formerRef
			}
		} else if os.IsNotExist(statErr) && wasFile {
			return f.drift(file)
		}
		if route == "" {
			f.unproven("could not classify " + original)
			return 0
		}
	} else {
		if !strings.HasSuffix(base, ".md") {
			return f.drift(file)
		}
		raw, ok := factsRead(file)
		if !ok {
			f.unproven("could not classify " + original)
			return 0
		}
		route = factsRoute(file, raw)
		if route == "task" {
			ref = factsRef(raw, factsTaskID)
		}
	}
	var name, text string
	var code int
	switch route {
	case "record", "task":
		name = "adr-lint"
		lintArgs := []string{file}
		if route == "task" {
			owners := factsOwners(dir, ref)
			if len(owners) != 1 {
				if taskIndex(file) {
					return 0
				}
				if ref != "" {
					ref = " (" + ref + ")"
				}
				reason := fmt.Sprintf("expected exactly one owning ADR%s, found %d.", ref, len(owners))
				if f.edit {
					fmt.Fprintf(out, "facts-first gate (ADR ownership) not satisfied yet for %s: %s Nothing is blocked, and it is not checked again until the file changes.\n", original, reason)
				} else {
					fmt.Fprintf(stderr, "facts-first gate FAILED (ADR ownership) for %s: %s\n", original, reason)
				}
				return 0
			}
			lintArgs = []string{owners[0], dir}
		}
		if boundary == "LockDrift" {
			f.pass = os.Getenv("QH_LOCK_DRIFT_PASS")
			text, code = f.lint(lintArgs, os.Getenv("QH_LOCK_DRIFT_FILE"))
			if text != "" {
				fmt.Fprintln(out, text)
			}
			return code
		}
		text, code = f.lint(lintArgs, "")
	case "postmortem":
		name = "postmortem-verify"
		text, code = f.gate(name, file)
	case "spec":
		if skip, reason := SpecSkip(file); skip {
			return 0
		} else if reason != "" {
			f.unproven(reason)
		}
		name = "spec-verify --draft"
		text, code = f.gate("spec-verify", "--draft", file)
	case "architecture":
		name = "arch-lint"
		text, code = f.gate(name, file)
	default:
		if !f.edit {
			fmt.Fprintf(out, "not-recognised: %s is not a QH record or task\n", original)
		}
		return 0
	}
	f.report(name, original, text, code)
	return 0
}
