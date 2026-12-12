package hooks

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

const artifactOutputLimit = 1024 * 1024

type shellBatch struct {
	ctx             context.Context
	timeout, window float64
	history         *historyAnswer
}

func batchPaths(v any) ([]string, bool) {
	a, ok := v.([]any)
	if !ok {
		return nil, false
	}
	paths := make([]string, 0, len(a))
	for _, element := range a {
		file, ok := element.(string)
		if !ok || !filepath.IsAbs(file) || strings.ContainsRune(file, 0) {
			return nil, false
		}
		paths = append(paths, file)
	}
	return paths, true
}

// runArtifactBatch emits progress as each gate finishes. A deadline or an
// unconfirmed cleanup also accounts for every path we could not attempt.
func runArtifactBatch(in io.Reader, stdout, stderr io.Writer, landing bool) int {
	data, err := io.ReadAll(in)
	batch, parseErr := parseJSON(string(data))
	paths, valid := batchPaths(get(batch, "paths"))
	syntax, validSyntax := batchPaths(get(batch, "syntaxPaths"))
	deadline, hasDeadline := get(batch, "deadline").(float64)
	window, _ := get(batch, "windowMs").(float64)
	timeout, _ := get(batch, "timeoutMs").(float64)
	if err != nil || parseErr != nil || !valid || len(paths) == 0 || !hasDeadline || math.IsInf(deadline, 0) || math.IsInf(window, 0) || window <= 0 || timeout < 100 || timeout > shkDefaultTimeoutMs ||
		landing && !nullish(get(batch, "syntaxPaths")) && !validSyntax {
		fmt.Fprintln(stderr, "quality-harness: invalid artifact batch; the gates did not run.")
		return 2
	}
	includeSaid := isTrue(get(batch, "said"))
	cwd, hasCwd := get(batch, "cwd").(string)
	payload := func(file string, syntax bool) func() string {
		return func() string {
			p := O()
			if hasCwd {
				p.Set("cwd", cwd)
			}
			if syntax {
				p.Set("tool_name", "Landing")
			}
			p.Set("tool_input", O("file_path", file))
			return stringify(p)
		}
	}
	complete := 0
	findings := false
	report := func(file string, done bool, said string) {
		if done {
			complete++
		}
		if strings.TrimSpace(said) != "" {
			findings = true
		}
		row := O("gated", file, "complete", done)
		if includeSaid && said != "" {
			row.Set("said", said)
		}
		fmt.Fprintln(stdout, stringify(row))
	}
	// Each checker owns a separate process group. Drain the active one on
	// interruption before the pre-merge caller removes its scratch checkout.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	history := archiveHistory(ctx, paths, deadline)
	for i, file := range paths {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "Interrupted. UNRUN artifacts:\n"+strings.Join(paths[i:], "\n"))
			for _, p := range paths[i:] {
				report(p, false, "")
			}
			return 3
		}
		remaining := deadline - nowMs()
		if remaining < 1000 {
			fmt.Fprintf(stderr, "The boundary's %.0fs window was exhausted before %s was gated. This is a budget, not a finding: gate fewer artifacts per boundary, or commit in smaller sets.\nUNRUN — all remaining artifacts were not checked:\n%s\n", math.Round(window/1000), file, strings.Join(paths[i:], "\n"))
			for _, p := range paths[i:] {
				report(p, false, "")
			}
			break
		}
		var verdict bool
		var said strings.Builder
		opts := &shellBatch{ctx: ctx, timeout: min(timeout, remaining), window: window, history: history[file]}
		status := shkRunShellHook(shkFactsGate, payload(file, false), stdout, io.MultiWriter(stderr, &said), &verdict, opts)
		report(file, verdict, said.String())
		if status != 0 {
			fmt.Fprintln(stderr, "The batch stopped after unconfirmed process cleanup. UNRUN artifacts:\n"+strings.Join(paths[i+1:], "\n"))
			for _, p := range paths[i+1:] {
				report(p, false, "")
			}
			if includeSaid {
				fmt.Fprintln(stdout, stringify(O("stopped", "cleanup-unconfirmed")))
			}
			break
		}
	}
	if !landing {
		return 0
	}
	if complete != len(paths) {
		return 3
	}
	for _, file := range syntax {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "Interrupted. Syntax check UNRUN for", file, "and remaining files.")
			return 3
		}
		remaining := deadline - nowMs()
		if remaining < 1000 {
			fmt.Fprintf(stderr, "Syntax check UNRUN for %s and remaining files: landing time budget exhausted.\n", file)
			break
		}
		opts := &shellBatch{ctx: ctx, timeout: min(timeout, remaining), window: window}
		if shkRunShellHook("post-edit-check.sh", payload(file, true), stdout, stderr, nil, opts) != 0 {
			fmt.Fprintf(stderr, "Syntax check UNRUN for %s and remaining files: checker cleanup was not confirmed.\n", file)
			break
		}
	}
	if ctx.Err() != nil {
		return 3
	}
	if findings {
		return 1
	}
	return 0
}
