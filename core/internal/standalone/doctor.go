package standalone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type inventory struct {
	version                             string
	skills, gates, templates, workflows int
}

func (in install) inventory() inventory {
	var manifest struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal([]byte(readText(filepath.Join(in.root, ".claude-plugin", "plugin.json"))), &manifest)
	counted := inventory{version: manifest.Version}
	for _, dir := range []string{"skills", "bin", "templates", "workflows"} {
		files, _ := os.ReadDir(filepath.Join(in.root, dir))
		for _, e := range files {
			switch {
			case dir == "skills" && e.IsDir():
				counted.skills++
			case !e.Type().IsRegular():
				continue
			case dir == "bin" && !strings.Contains(e.Name(), "."):
				counted.gates++
			case dir == "templates":
				counted.templates++
			case dir == "workflows":
				counted.workflows++
			}
		}
	}
	return counted
}

type release struct {
	looked, tagged bool
	head, note     string
}

type gitRead func(...string) (string, error)

func readGit(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	cmd.WaitDelay = time.Second
	hideGit(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return strings.TrimSpace(string(out)), err
}

var projectRemote = regexp.MustCompile(`(?i)[/:]quality-harness(?:\.git)?/?$`)

func (in install) releaseStatus(version string, git gitRead) release {
	if version == "" {
		return release{note: "the installed version is unreadable"}
	}
	clone := in.claude("plugins", "marketplaces", "quality-harness")
	if _, err := os.Stat(filepath.Join(clone, ".git")); err != nil {
		return release{note: "no marketplace clone at " + in.shown(clone)}
	}
	head, err := git("-C", clone, "rev-parse", "--short", "HEAD")
	if err != nil || head == "" {
		head = "?"
	}
	remote, err := git("-C", clone, "remote", "get-url", "origin")
	if err != nil || !projectRemote.MatchString(strings.TrimSpace(remote)) {
		return release{head: head, note: "the marketplace clone's origin is unset or points outside this plugin's repository"}
	}
	ref := "refs/tags/v" + version
	tags, err := git("-C", clone, "ls-remote", "--tags", "--refs", "origin", ref)
	if err != nil {
		return release{head: head, note: fmt.Sprintf("the remote could not be asked for v%s (%v)", version, err)}
	}
	tagged := false
	for line := range strings.SplitSeq(tags, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[1] == ref {
			tagged = true
			break
		}
	}
	return release{looked: true, tagged: tagged, head: head}
}

func (in install) homeReport(h history) (copies []string, looked bool) {
	dir := in.claude("bin")
	files, err := os.ReadDir(dir)
	fmt.Fprintln(in.out, "\n~/.claude/bin")
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(in.out, "  no ~/.claude/bin on this machine")
		return nil, true
	}
	if err != nil {
		fmt.Fprintln(in.out, "  COULD NOT LOOK —", err)
		return nil, false
	}
	seen := 0
	for _, e := range files {
		if !e.Type().IsRegular() {
			continue
		}
		name := e.Name()
		file := filepath.Join(dir, name)
		kind := "unidentifiable"
		switch {
		case marked(preamble(file), forwarderMark):
			kind = "forwarder"
		case isFile(filepath.Join(in.root, "bin", name)):
			kind = "copy"
			copies = append(copies, name)
		case h.identify(file).route != "":
			kind = "orphan"
		}
		fmt.Fprintf(in.out, "  %-15s %s\n", kind, name)
		seen++
	}
	if seen == 0 {
		fmt.Fprintln(in.out, "  nothing installed")
	}
	return copies, true
}

func (in install) claims() bool {
	fmt.Fprintln(in.out, "\nclaims ledger")
	data := os.Getenv("CLAUDE_PLUGIN_DATA")
	if data == "" {
		fmt.Fprintln(in.out, "  CLAUDE_PLUGIN_DATA is unset, so no completion event is being recorded.")
		return true
	}
	file := filepath.Join(data, "claims.jsonl")
	b, err := os.ReadFile(file)
	complete := true
	switch {
	case errors.Is(err, os.ErrNotExist):
		fmt.Fprintf(in.out, "  no ledger at %s yet — nothing recorded, which is not a rate of zero\n", in.shown(file))
	case err != nil:
		complete = false
		fmt.Fprintln(in.out, "  COULD NOT LOOK —", err)
	default:
		n := 0
		for line := range strings.SplitSeq(string(b), "\n") {
			if strings.TrimSpace(line) != "" {
				n++
			}
		}
		fmt.Fprintf(in.out, "  %d completion event(s) recorded — `qh claims-rate` reads the rate\n", n)
	}
	fmt.Fprintln(in.out, "  claim detection is WITHDRAWN — a 0 in that rate’s false half means the arm is off, not that nothing went wrong (BACKLOG \u00a7124).")
	return complete
}

func (in install) doctor() int {
	count := in.inventory()
	r := in.releaseStatus(count.version, readGit)
	return in.report(count, r)
}

func (in install) report(count inventory, r release) int {
	version := count.version
	if version == "" {
		version = "(version unreadable)"
	}
	fmt.Fprintln(in.out, "quality-harness", version)
	fmt.Fprintln(in.out, "  root      ", in.root)
	fmt.Fprintf(in.out, "  ships      %d skills · %d gates · %d templates · %d workflows\n", count.skills, count.gates, count.templates, count.workflows)
	// The native bundle has no source text from which to count lint call sites.
	fmt.Fprintln(in.out, "  adr-lint   Errors fail the lint. Advice alone does not block it.")
	h := in.history()
	copies, homeOK := in.homeReport(h)
	chosen := in.selected()
	fmt.Fprintln(in.out, "\ndrift")
	looked := isFile(filepath.Join(chosen.root, "bin", "qh"))
	switch {
	case !looked:
		fmt.Fprintln(in.out, "  COULD NOT LOOK — the installed native launcher is absent")
	case len(chosen.plan(false)) > 0:
		fmt.Fprintln(in.out, "  differs — `qh sync-standalone --link` previews repairs")
	default:
		fmt.Fprintln(in.out, "  the standalone install matches this plugin")
	}
	left := chosen.orphans(h)
	if left.unknown > 0 {
		fmt.Fprintf(in.out, "  ⚠ %d file(s) could not be identified either way. This section is a partial look.\n", left.unknown)
	}
	fmt.Fprintln(in.out, "\nrelease")
	switch {
	case !r.looked:
		fmt.Fprintln(in.out, "  COULD NOT LOOK —", r.note)
	case r.tagged:
		fmt.Fprintf(in.out, "  %s is a published tag (marketplace clone at %s)\n", version, r.head)
	default:
		fmt.Fprintf(in.out, "  %s has NO tag on the remote. Marketplace clone at %s.\n", version, r.head)
	}
	ledgerOK := in.claims()
	fmt.Fprintln(in.out)
	if len(copies) > 0 {
		fmt.Fprintf(in.out, "%d COPY(-ies) installed: %s\n", len(copies), strings.Join(copies, ", "))
		fmt.Fprintln(in.out, "A copy stays on one version. Run `qh sync-standalone --link` to preview replacement with a forwarder.")
		return 1
	}
	if !homeOK || !looked || !ledgerOK || !r.looked || left.unknown > 0 {
		fmt.Fprintln(in.out, "Some of this could not be read, so this is not a clean bill — only an incomplete one.")
		return 2
	}
	fmt.Fprintln(in.out, "Nothing to act on. This describes this machine only.")
	return 0
}
