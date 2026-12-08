# adr-lint Go port: where the time went, and what was kept

Up: `docs/port/00-index.md`. Method: eyes first, measure, one change one measure. Host: 32 cores, shared (load 4-8 from other work), so a run varies by about 0.4 s. Corpus: the 137 qh records (`golden/compare.sh . qh`). Output checked byte-equal against the first Go run after every kept change; `compare.sh . qh` = 0 differ at the end.

## Hooks (env, unset = no cost)

`ADR_LINT_CPUPROFILE=f` (pprof CPU), `ADR_LINT_TRACE=f` (runtime/trace), `ADR_LINT_STATS=1` (stderr: git and `bash -n` subprocess counts, per-record wall and start offset), `ADR_LINT_WORKERS=N` (existing; N=1 is the serial run). Code: `go/cmd/adr-lint/profile.go`.

## Before (9.0 s wall, 70.6 s CPU user, 6.3 s sys, 7.7 cores busy of 32)

| phase | wall | CPU | note |
|---|---|---|---|
| read models (tracked list, record index, cycles) | under 0.5 s | small | built once under sync.Once; not the problem |
| workers (137 records, N=NumCPU) | about 9 s | 64 s of 70 s | 91% of samples under `shared.lint` |
| writer (ordered print, survival note) | negligible | negligible | |

Top functions (flat): regexp `machine.add` 31%, `machine.step` 14%, `machine.match` 4%, `indexbytebody` 5%, `memmove` 5%, `lexJS` 1.8%. By cumulative: `Protected` (the evidence checks) 77%, `testlookup.scanAll` 57%, `JSTestLookup` 48%, `CheckTestLock`/`SnapshotLock` 21-23%, `fileLockDigests` 20%, `iterBddCalls` 16%, `mutationLabels` 9% (json), `CheckEnforcement` 12%. Subprocesses: 1700 git, 390 `bash -n`.

Scaling before (wall): N=4 14.3 s, N=8 8.5 s, N=16 8.0 s, N=32 11.6 s (CPU grows with N: 55, 58, 64, 79 s). One record alone, in a quiet process: ADR-045 4.5 s wall, 4.4 s user, so a record is one serial chain of regex work.

## The serial point, from the numbers

Not a lock and not the writer. Two things: (1) each record re-did work that is a function of a test file alone (a regex scan of the whole file for every test name it cites, lexing, digesting every test body), so CPU was 5x what the repo needs, and (2) one record is an unbroken serial chain (user = wall for a record alone), so the batch can never beat its longest record: 4.5 s before, about 1.0 s after. Past N=8 the batch is bound by that chain plus the host's shared load, not by workers.

## Changes, one at a time (wall of the 137-record batch; same host, noise about 0.4 s)

| # | change | where | wall | user CPU | kept |
|---|---|---|---|---|---|
| 0 | baseline | | 9.0 s | 70.6 s | |
| 1 | JS test-head scan memoised per text (it ran once per cited test name) | `testlookup/testbody.go` `jsLookupHeads` | 5.9 s | 43.7 s | yes |
| 2 | `fileLockDigests` memoised per (text, suffix, hasher); `mutationLabels` memoised per Corpus (it parsed tests/mutations json per record) | `testlookup/snapshot.go`, `checks/io/pointers.go` | 3.1 s | 23.9 s | yes |
| 3 | the memos made single-flight (sync.Once per key) so 32 workers do not build the same entry together; lex cache cap 32 -> 4096 (it was cleared every 32 files) | same files, `testlookup/lexjs.go` | 3.2 s (no wall change) | 21 s | yes, CPU only |
| 4 | git answers memoised per run in `cachedEnv.Git` (rev-parse of one directory, check-ignore, show HEAD:path came once per record) | `cmd/adr-lint/env.go`, `profile.go` | 2.7-2.9 s | 20 s (sys 5.6 -> 3.7 s) | yes, git calls 1700 -> 778 |
| 5 | `bash -n` memoised per fence | `cmd/adr-lint/shell.go` | no change: 390 -> 387 calls, the fences are distinct | | reverted |

Not done: splitting a record's per-task evidence loop (`Protected`) across workers. After change 4 the longest record is about 1 s alone and about 2 s in the batch; that is the next floor (CPU 20 s / 32 cores would be 0.7 s). It needs the per-task Fork/merge order of concurrency.md rows 12, 18; left for a decision.

## After (2.7 s wall, 19.3 s CPU, 3.8 s sys at N=32)

| N | wall | user |
|---|---|---|
| 1 | 14.5 s | 14.5 s |
| 2 | 8.0 s | 15.1 s |
| 8 | 2.9 s | 15.9 s |
| 32 | 2.7 s | 19.3 s |

N=1 and N=32 outputs are byte-identical (`cmp`), and identical to the pre-change output. `compare.sh . qh`: 137 records, 0 differ, py 29.4 s, go 2.8 s. `go test ./testlookup ./checks/io` green. The memos are package-level `sync.Map`s keyed by file text or Corpus pointer: they live for the process, and a long-lived server reusing the package would need an eviction policy (the batch and one-record CLI do not).

## Regexps compiled once, memos in the run (rule: a regexp is compiled once, never in a func body or a loop)

Class: a `regexp.Compile` or `MustCompile` (or `reMust`) inside a func body. Counted with a go/ast walk over non-test code (`regexp.*Compile` plus the `reMust` helper): 22 in-func sites before (2 of them the `reMust` wrappers). Static patterns (9 sites: `invalidatesToken`, `parseHTTPSNetloc`, `checkURLCitation` x2, `strictFrom`, `siblingNumber`, `TestBody` ruby end, two backtick scans in `pointers.go`) became package-level vars. Patterns built from data: `testlookup` ones (`ExtractTestBody` swift, `TestBody` x4, `JSHelperHeads`, `heredocSpan`, `GoDirectTestDefinitions`) go through `Memo.Regexp`, one compile per distinct pattern per run (single-flight); `pathMatchesDeclaration` became `declarationMatcher` (a glob compiled once per declaration, not once per tracked file); `-run/-k` patterns and section headings are compiled once per check call (call-local map); `HeaderVal` reads a table built at start for the 12 header names the checks use. After: the sites left are the two `reMust` wrappers, `headerRe`, `Memo.Regexp`, `globToRegexp` (once per declaration), the `filterRes` and `sectionHeading` caches: none runs per record, per test name or per file.

Run-scoped state: `testlookup.Memo` (lex, mask, digests, JS heads, regexps) and `checksio.Run` (mutation labels, the Memo) are built once per git root in `cmd/adr-lint/shared.go` (`runFor`) and carried by `World.Run`; a nil Run or Memo builds every answer afresh. The package `sync.Map`s (3) and the two mutex-guarded cache maps (`lexCache`, `maskCache`) are gone: 0 `sync.Map` and 0 mutable package maps in non-test code. Left at package level and not memo state: read-only tables and the `ADR_LINT_STATS` counters in `cmd/adr-lint/profile.go` (off by default). The `Memo` methods replaced the plain functions of `testlookup` that reach LexJS/MaskLockNoncode (25 functions became methods), so the memo is passed, not global; a long-lived server gets a fresh Memo per run, so the eviction note above no longer applies.

Measured (137 records, one run per variant, noise about 0.4 s, host shared): wall 2.9 / 2.6 s before, 2.7 / 2.7 s after (no change); user CPU 20.5 / 21.1 s before, 19.0 / 20.3 s after (about 5%). Kept for the rule, not for speed. `go test ./...` green; `compare.sh . qh`: 137 records, 0 differ, py 29.9 s, go 2.8 s; N=1 (15.0 s) and N=32 (2.9 s) outputs `cmp` identical, and identical to the output before the change.
