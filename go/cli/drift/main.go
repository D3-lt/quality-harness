// Package drift implements the qh-drift test isolation checks.
//
//	qh-drift static [--repo DIR] [PATH...]     exit 1 findings, 0 none, 2 could not run
//	qh-drift dynamic [--bound F] FILE...       per-host durations (dynamic.go, built with -tags drift_dynamic)
package drift

import (
	"flag"
	"fmt"
	"io"
	"os"

	"adrlint/corpus"
	"adrlint/drift"
)

const usage = "usage: qh-drift static [--repo DIR] [PATH...] | qh-drift dynamic [--bound F] FILE..."

// dynamicRun is set by dynamic.go (package go/drift/dynamic); nil would mean it is not built in.
var dynamicRun func(args []string, stdout, stderr io.Writer) int

// Main runs the static or dynamic drift report.
func Main(args []string) int { return run(args, corpus.Real{}, os.Stdout, os.Stderr) }

func run(args []string, env corpus.Env, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "static":
		return runStatic(args[1:], env, stdout, stderr)
	case "dynamic":
		if dynamicRun == nil {
			fmt.Fprintln(stderr, "qh-drift: dynamic is not built into this binary (go build -tags drift_dynamic)")
			return 2
		}
		return dynamicRun(args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, usage)
	return 2
}

func runStatic(args []string, env corpus.Env, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("static", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", ".", "repository root")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	out, err := drift.Static(drift.StaticIn{Env: env, Root: *repo, Paths: fs.Args()})
	if err != nil {
		fmt.Fprintln(stderr, "qh-drift: could not run:", err)
		return 2
	}
	for _, u := range out.Unread {
		fmt.Fprintln(stderr, "qh-drift: skipped (unparsable):", u)
	}
	for _, f := range out.Findings {
		fmt.Fprintln(stdout, f.String())
	}
	fmt.Fprintf(stderr, "qh-drift: %d findings, %d silenced by \"qh-drift: ok\", %d test files\n", len(out.Findings), out.Silenced, out.Files)
	if len(out.Findings) > 0 {
		return 1
	}
	return 0
}
