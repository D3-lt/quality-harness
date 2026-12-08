// Package corpus is the one door to everything outside the process that adr-lint reads or writes.
//
// Words first. adr-lint is a pipe: read the record, its tasks and git's answers, run pure checks,
// print one verdict. Every outside thing (a file, a directory, git, an environment variable, the
// clock, stdout and stderr, the atomic write of the survival note) is reached through one interface,
// Env, with a Real (os, and git run with a bounded timeout) and a Fake (an in-memory tree and scripted
// git answers). Checks and the report never import os or os/exec; they are handed an Env, like a clock.
// A test that needs a real directory, a real git or a real wait is a missing wrapper.
//
// Corpus sits on top of an Env and is the shared read-only view of one run: git ls-files is asked
// ONCE (Tracked, memoized, safe to share between workers), a blob at HEAD is read once per path,
// and a git config key once. "Could not look" and "looked and found nothing" stay different
// answers (OK=false versus an empty Paths), as in the Python (ADR-005).
//
// Invariants. Every exported function and method takes one input struct and returns one output
// struct (+ error); the zero value of a field is its default. Tracked and ShowHead never fail
// loudly: git not running, a non-zero exit or an unscripted Fake call is OK=false. Text read through
// ReadText is decoded like Python's errors="replace" (DecodeReplace). Real runs git with
// GIT_OPTIONAL_LOCKS=0 and a timeout (default 10 s), as record.git_read_env does.
//
// Source: plugin/bin/adr-lint tracked_or_unignored_paths 4328, tracked_text 6290, committed_lines 355,
// advice_survival_path 6545, record_advice_survival 6619 (the write); plugin/lib/record.py git_root,
// git_read_env, NO_WINDOW. docs/port/00-index.md sections 2 and 3.
package corpus
