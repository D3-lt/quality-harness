package standalone

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// A stale session can still run the sync command. Prefer the registered
// bundle over a newer-looking leftover directory in the cache.
func (in install) selected() install {
	if root := in.resolve(false); root != "" && isFile(filepath.Join(root, "bin", "qh")) {
		in.root = root
	}
	return in
}

func (in install) sync(link, apply bool) int {
	running := filepath.Base(in.root)
	in = in.selected()
	if !isFile(filepath.Join(in.root, "bin", "qh")) {
		fmt.Fprintln(in.err, "sync-standalone: could not locate the installed plugin's native launcher. No files were changed.")
		return 2
	}
	active := filepath.Base(in.root)
	if numericRelease.MatchString(running) && numericRelease.MatchString(active) && active != running {
		fmt.Fprintf(in.out, "Note: this command is running from %s but %s is installed. Syncing from the installed version.\n", running, active)
	}
	fmt.Fprintln(in.out, "source:", in.root)
	work := in.plan(link)
	if len(work) == 0 {
		if link {
			fmt.Fprintln(in.out, "Every gate already forwards to this plugin — nothing for --link to do.")
			if other := in.plan(false); len(other) > 0 {
				fmt.Fprintf(in.out, "\n%d file(s) outside --link need a separate refresh.\n", len(other))
				in.printPlan(other)
				fmt.Fprintln(in.out, "Run without --link, then with --apply, to copy those.")
			}
		} else {
			fmt.Fprintln(in.out, "The standalone install already matches this plugin. Nothing to do.")
		}
		in.printOrphans()
		return 0
	}
	writable := in.printPlan(work)
	skipped := ""
	if n := len(work) - len(writable); n > 0 {
		skipped = fmt.Sprintf(", %d left alone", n)
	}
	if !apply {
		if link {
			fmt.Fprintf(in.out, "\n%d entry(s) to install%s. Re-run with --link --apply to write them.\n", len(writable), skipped)
			fmt.Fprintln(in.out, "Forwarders select the installed plugin at call time. Skills and templates are never linked.")
		} else {
			fmt.Fprintf(in.out, "\n%d file(s) differ%s. Re-run with --apply to copy them, or with --link to preview version-independent gate forwarders.\n", len(work), skipped)
		}
		in.printOrphans()
		return 0
	}
	backup := in.claude(".quality-harness-backup", time.Now().UTC().Format("2006-01-02T15-04-05.000000000Z"))
	written, kept := 0, 0
	for _, e := range writable {
		archived, err := in.write(e, backup)
		if archived {
			kept++
		}
		if err != nil {
			fmt.Fprintf(in.err, "  could not write %s: %v\n", in.shown(e.target), err)
			continue
		}
		written++
	}
	if kept > 0 {
		fmt.Fprintf(in.out, "\nKept %d original(s) in %s\n", kept, in.shown(backup))
	}
	if link {
		fmt.Fprintf(in.out, "Installed %d of %d entry(s)%s.\n", written, len(writable), skipped)
	} else {
		fmt.Fprintf(in.out, "Copied %d of %d file(s)%s.\n", written, len(writable), skipped)
	}
	if _, onPath := pathWinner(in.home, os.Getenv("PATH"), runtime.GOOS == "windows"); !onPath && written > 0 {
		fmt.Fprintf(in.out, "\nNote: %s is NOT on this shell's PATH, so bare gate names will not reach commands installed there. Add it to the PATH used by your agent and terminal, or use a full path.\n", in.shown(in.claude("bin")))
	}
	in.printOrphans()
	if written != len(writable) {
		return 1
	}
	return 0
}

func (in install) printPlan(work []entry) []entry {
	var writable []entry
	for _, e := range work {
		note := ""
		if e.why != "" {
			note = "  (" + e.why + ")"
		}
		fmt.Fprintf(in.out, "  %-10s %s%s\n", e.state, in.shown(e.target), note)
		if e.state != "skipped" {
			writable = append(writable, e)
		}
	}
	return writable
}

func (in install) printOrphans() {
	left := in.orphans(in.history())
	if len(left.retired) == 0 && left.unknown == 0 {
		return
	}
	fmt.Fprintln(in.out, "\nNo longer shipped by this plugin:")
	for _, item := range left.retired {
		fmt.Fprintf(in.out, "  orphan   %s — %s\n", item.relative, item.proof.citation())
	}
	if len(left.retired) == 0 {
		fmt.Fprintln(in.out, "  none this tool can prove it wrote")
	}
	if left.unknown > 0 {
		fmt.Fprintf(in.out, "  %d further file(s) could not be identified either way, and are not listed. They may belong to another tool.\n", left.unknown)
	}
	fmt.Fprintln(in.out, "This tool does not remove any of them. Neither --apply nor --link touches a file in this section.")
}
