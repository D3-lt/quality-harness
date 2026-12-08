// Package task ports check_task (plugin/bin/adr-lint 1743) and the checks that read what it returns: the proof
// map, the TDD step, the Acceptance fence reading (segments, inert guards, vacuity, parse, background jobs),
// the README row widths, reachability consistency, the Go acceptance fences, the Produces symbols, the filter
// selection, the Status gate and spec coverage.
//
// A check is In -> Out. Everything outside (files, git, the shell that parses a fence) comes through
// checksio.World and the Shell port; findings go into the report.Findings the caller passes, in Python's order.
package task
