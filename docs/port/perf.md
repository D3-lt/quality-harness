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

## Native plugin measurements, 2026-12-12

The v4 candidate was measured on macOS arm64, Apple M5, Go 1.27.4. The table
includes startup, platform selection and checksum verification through the
installed launcher. Each command starts with an empty verdict index in its
own committed Git fixture. Each record has three pending tasks in a chain.
Fixture creation is outside the timer. The repeat column is the median of
three more invocations in fresh processes. The benchmark checks the answers
across runs, including completeness and readiness. It excludes the probe’s
run metadata when comparing output.

| Command | ADRs / tasks | First (s) | Repeat (s) | Peak RSS (MiB) |
|---|---:|---:|---:|---:|
| `work-next --json` | 300 / 900 | 0.337 | 0.314 | 38 |
| `adr-lint --batch` | 300 / 900 | 0.601 | 0.099 | 67 |
| `corpus-probe --json` | 300 / 900 | 1.357 | 0.887 | 54 |
| `work-next --json` | 500 / 1,500 | 0.559 | 0.497 | 44 |
| `adr-lint --batch` | 500 / 1,500 | 1.150 | 0.135 | 93 |
| `corpus-probe --json` | 500 / 1,500 | 2.230 | 1.339 | 78 |

Peak RSS covers the direct process only. Filesystem caches were left alone.
Record complexity, Git history, locked tests and host load all affect these
numbers. To reproduce from the repository root on macOS or Linux, run

```bash
scratch=$(mktemp -d)
bash go/install.sh --plugin "$scratch/plugin"
QH_BENCH_BIN="$scratch/plugin/bin/qh" QH_BENCH_RECORDS=500 \
  GOMAXPROCS=4 ADR_LINT_WORKERS=4 go test -C core -p 1 \
  ./cmd/qh/corpus_bench_test.go -run '^$' -bench '^BenchmarkCorpus$' -benchtime=4x -count=1
GOMAXPROCS=2 go test -C core -p 1 ./hooks -run '^$' -bench '^BenchmarkDailyLedger$' -benchmem -benchtime=800ms -count=3
```

### Core profile on a synthetic 272-record corpus

A local rehearsal of the next major default on the same host used the
[core profile](../CORE-PROFILE.md), 816 tasks, three workers and the
same fresh-process benchmark. The fixture used a test manifest. It is
independent of the external reviewer's corpus.

| Command | First (s) | Median of three repeats (s) |
|---|---:|---:|
| `adr-next docs/adr --all --json` | 0.161 | 0.149 |
| `work-next --json` | 0.289 | 0.270 |
| `adr-lint --batch` | 0.694 | 0.092 |
| `corpus-probe --json` | 1.501 | 0.910 |

To repeat on this checkout, use `--core` in the install command above and set
`QH_BENCH_RECORDS=272`, `GOMAXPROCS=3` and `ADR_LINT_WORKERS=3`.

### Checks on a repository with history

A clean checkout of `8ecdb9808` supplied 137 top-level ADRs and 413 task
files. The full probe saw 147 records including archives. Single runs of the
Go executable before and after the performance changes took 5.15 → 2.10 s
for a fresh lint batch, 4.58 → 0.91 s for work selection, and 17.84 → 3.89 s
for the full probe. Repeat lint took 0.066 s. Lint and work-selection output
matched byte for byte. The probe now isolates its session from standalone
copies in the user's home directory.

A temporary Go build overlay counted successful calls to `os.Open` and
`os.ReadFile` in the Go sources. It covered child invocations of the
executable and excluded Git internals. Immediately before and after the
final read audit, cold lint went from 1,733 calls to 1,181 for 1,181 distinct
paths. Repeat lint needed six. Work selection went from 2,953 to 1,728 calls
across the parent and readiness child. Reads of the project configuration
fell from 258 to one. The signature-based lock reader rechecks inputs and
bypasses reuse on recent changes or when the platform lacks a trustworthy
signature. Separate invocations always start a new in-memory cache.

### Allocations in the check ledger

`BenchmarkDailyLedger` uses 2,000 checks and 20,000 observable writes in
20 sessions. The initial reuse lookup took 27.8 ms and allocated 57.1 MB.
Validating observable rows without constructing a full object brought it to
10.6 ms and 17.4 MB. A malformed row or an uncovered write can still veto a pass.

Allocation profiles then pointed to whole-file reads and construction of
JSON objects. Each scan now reuses a local buffer across session files.
The write hook streams check rows, validates each complete row and decodes
only the ID. The table compares that change on the same host, using medians
of three 800 ms benchmark runs with `GOMAXPROCS=2`. Bytes are allocations
per operation, including temporary objects.

| Operation | Before (ms) | After (ms) | Before (B/op) | After (B/op) | Before → after (allocs/op) |
|---|---:|---:|---:|---:|---:|
| Count check records | 5.25 | 1.50 | 12,935,220 | 66,751 | 214,016 → 15 |
| Capture session prefixes for a checked commit | 1.67 | 1.58 | 4,276,064 | 225,256 | 181 → 143 |
| Check for unseen writes | 3.81 | 3.67 | 4,276,419 | 225,232 | 182 → 142 |
| Look up a reusable pass | 10.04 | 9.67 | 17,431,140 | 13,380,193 | 214,244 → 214,205 |

Only `--commit` with a fast check captures session prefixes. This extra
read can establish that a write logged during a ledger outage preceded the
new check. Ordinary reuse still requires the existing ordering evidence.
The reuse lookup still builds the full ledger index. Its allocations remain
the largest cost in this benchmark.

### Deferred work and archived receipts

On the same pre-archive checkout of `c6e389f305` (137 active decisions,
336 deferred rows), `adr-debt docs/adr` repeatedly read the backlog and the
archives it links to. Receipt lookup accounted for 93% of sampled CPU and
99% of allocated bytes. The reader now indexes each destination once per
invocation, reuses direct archive lookups and drops the index on return.

| One profiled scan | Wall time | Bytes allocated | Allocations |
|---|---:|---:|---:|
| Before | 51.478 s | 4,380,563,392 | 458,473 |
| After | 0.557 s | 42,845,568 | 141,880 |

These are single iterations on macOS arm64, Apple M5, Go 1.27.4,
`GOMAXPROCS=3`. Both reports matched after normalizing checkout paths.
Use this smaller repeatable benchmark to isolate receipt lookup for 128
sources and 100 links to one archive. It excludes the rest of the scan.

```bash
GOMAXPROCS=3 go test -C core -p 1 ./internal/gates -run '^$' \
  -bench '^BenchmarkDebtBacklogReceipts$' -benchmem -benchtime=3x
```
