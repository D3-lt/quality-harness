package main

import (
	"os/exec"
	"regexp"
	"strings"
	"time"

	"adrlint/checks/task"
)

// realShell runs `bash -n` over a fence (fence_parses, adr-lint 3914). Only this file starts the shell.
type realShell struct{}

var bashPrefix = regexp.MustCompile(`^[^:]*bash(?:\.exe)?: (?:line [0-9]+: )?`)

func (realShell) Syntax(in task.SyntaxIn) task.SyntaxOut {
	bashCalls.Add(1)
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(in.Fence)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return task.SyntaxOut{Status: "unrun", Detail: "`bash` could not be run (" + errName(err) + ")"}
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			return task.SyntaxOut{Status: "ok"}
		}
		first := "exit " + exitCode(err)
		for _, ln := range strings.Split(stderr.String(), "\n") {
			if s := strings.TrimSpace(ln); s != "" {
				first = s
				break
			}
		}
		return task.SyntaxOut{Status: "error", Detail: bashPrefix.ReplaceAllString(first, "")}
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		return task.SyntaxOut{Status: "unrun", Detail: "`bash` could not be run (TimeoutExpired)"}
	}
}

func errName(err error) string {
	if _, ok := err.(*exec.Error); ok {
		return "FileNotFoundError"
	}
	return "OSError"
}

func exitCode(err error) string {
	if e, ok := err.(*exec.ExitError); ok {
		return strings.TrimSpace(strings.TrimPrefix(e.ProcessState.String(), "exit status"))
	}
	return "1"
}
