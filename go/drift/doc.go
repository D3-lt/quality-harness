// Package drift finds the class "a unit test reaches outside": the wall clock, a sleep, a real network, the real
// environment, a real subprocess, instead of a fake (docs/port/drift.md).
//
// static.go scans test files (Go through go/ast, JS through a small lexer and regexps compiled once) and returns one
// Finding per call. A line carrying, or following a line carrying, the comment `qh-drift: ok <why>` is silenced and counted.
// Every file read goes through corpus.Env, so a test of the scanner needs no disk.
package drift
