# adr-lint: the input-addressed verdict index (PoC)

Up: `docs/port/00-index.md`. Lane: PoC, branch `poc/adr-index`. Code: `go/cmd/adr-lint/record.go` (recorder),
`index.go` (run inputs, one run with the index), `index_check.go` (validation), `index_file.go` (N-Quads file),
`index_unix.go` / `index_other.go` (mmap, flock), `sig_*.go` (stat signature). Measured 2026-12-08 on the 32-core
shared host (load 3-4 from other work, noise about 0.4 s), over this repository's 137 records.
Moved 2026-12-09: the recorder, the validation and the file are package `go/inputs` (`record.go`, `check.go`,
`store.go`, `sig_*.go`); adr-lint keeps `index.go` (one run with the index). adr-next keeps its lock reader's
answers in the same file, one entry per task file, its text's digest in the value: `docs/port/adr-state.md`, "Kept
lock answers". Those values are JSON objects (`{"task": ..., "blocks": [...]}`): adr-lint before the move decodes
every verdict as its own object and took a file with any other shape for corrupt, dropping every entry in it.

## Promise

With the index, `adr-lint` (one record and `--batch`) prints byte-identical stdout, stderr and exit code to a run
without it, for every input state; a record is re-linted whenever any input it read changed (its md, its tasks, a
test file a lock or Tests row reads, a code file a pointer or enforcement check reads, git HEAD and what git answered,
the binary and the pysha beside it, every env knob the lint reads). Windows writers now use LockFileEx. A query API is deferred.

## How it works

- Nothing is listed by hand. Every question the lint asks the outside goes through `corpus.Env`. The run puts a
  recorder (`recEnv`) directly over the process (`corpus.Real`), under the run's cache, so each distinct question
  that reaches the outside is noted once with a digest of its answer: file reads (git blob sha of the bytes, or the
  error text), stats, directory listings, git calls (dir, args, stdin; exit code and sha256 of stdout), env reads
  (sha256 of the value, never the value), path resolutions, the clock (the local date). Any write through the lint's
  Env marks the run unstorable.
- Run inputs no Env call carries: the binary (sha256), the `.pysha` beside it, the `bash` and `git` binaries on PATH,
  the environment git and bash run under (`GIT_*`, `LC_*`, `HOME`, `XDG_CONFIG_HOME`, `PATH`, `LANG`, `TZ`,
  `BASH_ENV`, `SHELLOPTS`, ...), the date, and HEAD's tree.
- The key of a verdict is the working directory plus the argument list, so `adr-lint X` and `--batch` naming X share an
  entry, and two worktrees never share one.
- The records linted in one process share their read models (record index, cycles, test lookups), so their questions
  cannot be told apart. They share one input set (a group). The group is complete by construction: the lint is a
  function of the answers it got, so if every question answers the same, the same output follows.
- Validation asks every distinct input of the groups needed again, of `Real`, with no cache, on NumCPU workers. Three
  are cheaper with the same answer: a read whose file still has the stat signature (size, mtime, ctime, inode,
  device) it had when it was read, and was older than the run's start minus 2 s, is not read again; `git show HEAD:p`
  stands while HEAD's tree is the one recorded (re-asked when it moved); the `check-ignore --stdin` calls are asked as
  one call over the union of their paths and each call's answer is rebuilt per path. A mismatch in any of them only
  costs a re-lint.
- Verdicts of exit 2 (could not run) are never stored. A run whose HEAD tree moved while it linted is not stored.
- The survival note stays outside the index: the writer runs for every record, hit or miss, on its own Env, as before.
- File: `$(git rev-parse --git-common-dir)/quality-harness/adr.index`, shared by worktrees, never tracked. N-Quads:
  `<n:i>` nodes (kind, key, value, stat signature), `<g:id> <qh:reads> <n:i> <g:id>` input sets, `<r:k>` entries
  (key, group, verdict JSON). The last line is the sha256 of every byte before it. Readers mmap the file and take no
  lock. The writer takes `adr.index.lock` with a non-blocking flock (a busy lock drops this run's entries), re-reads
  the file, merges its entries over theirs, drops unreferenced groups, writes a temp file, fsyncs, renames. A missing,
  cut, other-format or checksum-failing file is no index and is rebuilt.
- Bounded (2026-12-23): a reader keeps every entry but only the input sets of the keys it asks (`inputs.LoadFor`),
  and checks the file's bytes in place rather than copying them; every line is still parsed and checked, so a file
  that is no index stays no index, and `Validate` takes no entry whose set the index did not read. The writer drops
  the entries of directories that no longer exist (`inputs.KeyDir` reads the directory from either writer's key;
  links are resolved, so a worktree named two ways is one) and keeps adr-lint's and adr-next's lines under
  `QH_ADR_LINT_INDEX_MAX_MB` (default 32): over it, entries go until those lines are under three quarters of it,
  the other directories first (a whole directory at a time, the heaviest first), then this directory's older
  entries (the heaviest first); an entry's weight is the bytes it holds in the file, its verdict included. The
  save's own entries stay while they fit the budget, and go only when they alone overflow it. adr's structure
  lines are carried through and not counted.
  Before this the file only grew: a run of single-record lints stores one input set per record, nothing dropped a
  removed worktree's entries, and every reader decoded every set. One adopter's clone reached 364 MB, and each
  `adr-lint` call there peaked at 2.56 GB before it read a record.
- Knobs: `QH_ADR_LINT_INDEX=off` disables it; `QH_ADR_LINT_INDEX_MAX_MB` bounds it; `QH_ADR_LINT_INDEX_FILE` moves the file (measurement only);
  `QH_ADR_LINT_INDEX_DEBUG=<file>` appends timings there (never to the run's streams). `ADR_LINT_STATS`,
  `ADR_LINT_CPUPROFILE` and `ADR_LINT_TRACE` disable the index, since they report what the run did.

## Profile before building (the batch without an index)

`--batch` over the 137 records: 2.72 s wall, 19.1 s user, 4.05 s sys, 329 MB max RSS; 804 git calls, 389 `bash -n`.

| where (CPU samples 18.7 s, pprof) | cum |
|---|---|
| per-record lint (`shared.lint`) | 77% |
| of which the task branch / the evidence checks (`Protected`) | 72% / 65% |
| read models built once under `sync.Once` (lock digests 17%, `scanAll` 17%), inside the first records | 27% |
| regexp engine, flat (`machine.add` 30%, `step` 13%, `match` 7%) | about 55% |

There is no fixed phase before the records: the first record starts 1 ms in. The read models are built lazily by the
first wave of 32 records (those take 0.7-2.0 s each), the last record starts at 2.08 s and takes 0.2 s.

## Measured (one run per variant; every index run byte-compared with an index-off run in the same tree)

| case | index off | index on | stdout, stderr, exit |
|---|---|---|---|
| cold (no index) | 2706 ms | 3157 ms | identical |
| warm, nothing changed | 2644 ms | 282 ms (9.4x) | identical |
| one ADR md changed (a second Status line; changes the output) | 2605 ms | 2971 ms (all 137 re-linted) | identical |
| same state again | | 298 ms | identical |
| one test file changed (`tests/test-hygiene.test.mjs`, read by 121 records) | 2237 ms | 4947 ms (all re-linted; an earlier run of the same case 3310 ms) | identical |
| 4 cold runs at once | | 8.9-9.1 s each; 1 wrote, 3 found the lock busy | all 4 identical |
| 4 warm runs at once | | 483-511 ms each | all 4 identical |
| two worktrees of one clone, different branches | | cold 3021 / 3221 ms, warm 274 / 277 ms, 274 entries in one file | all identical |
| one record, `--advice-survival` | 1441-1648 ms | cold 1737-1810 ms, warm 155 ms | identical, survival lines advance as without |

Warm, where the time goes: run inputs and load 80-110 ms (hashing the binaries, decoding 3 MB), asking 9065 inputs
60-80 ms (the 124 `git ls-files` calls are the longest leg), the rest is the process and the writer. The cold run
pays 0.3-0.6 s for the stat signatures, the blob hashing and the 3 MB write.

## The finding that shapes the next step

Per-record dependencies do not pay on this corpus at the level of raw reads. Measured with a per-record recorder (each
record over its own read models, so every read was attributed; cold 20 s, so not kept): every record reads every
record's md (the record index, cross-record cycles, pointers), 121 records read every test file (lock snapshots, test
lookups), 1391 inputs are read by all 137 records and 4507 by 121; only 2940 inputs (mostly task files) have one
reader. So one ADR md or test file changed re-lints everything, with or without attribution; only a task-file edit
would re-lint fewer. The next step is early cutoff at the shared read models: record a record's query of a read model
(the record index for a directory, "is this name defined in the tests", the cycles of a corpus) with its answer, keep
the model's own raw reads as the model's inputs, and on a change rebuild the model once and compare each query's
answer. It needs every read model's query surface to be the only way to it; that is the part to prove.

## Falsification (run for real; each from a warm index, then the index run against an index-off run)

| neighbour | index | result |
|---|---|---|
| env knob the lint reads: `ADR_LINT_PLUGIN_ROOT` with a trailing slash | 0 of 137 valid | identical (stdout differs from base) |
| env knob the lint reads: `HOME` | 0 valid | identical |
| env knob only the writer reads: `QUALITY_HARNESS_STATE_DIR` | 137 valid | identical |
| a task file a record read deleted | 0 valid | identical (stdout differs from base) |
| HEAD moved, no file change (empty commit) | 137 valid | identical |
| HEAD's tree moved, working tree unchanged | 0 valid | identical |
| the `.pysha` beside the binary changed | 0 valid | identical |
| an index written by an older binary (one byte appended to the binary) | 0 valid, then 137 for that binary, then 0 for the new | identical |
| an index in another format | ignored, rebuilt | identical |
| an index cut by 1000 bytes | ignored, rebuilt | identical |
| a verdict edited inside the file, inputs intact | first run: 137 valid, served the edit (DIFFERS); after the checksum line: ignored, identical | fixed |
| two worktrees, different branches, one file | each keyed by its own directory | identical |

What could have made this look green while wrong: the byte compare runs the same binary with `QH_ADR_LINT_INDEX=off`,
so a defect in the lint itself would show on both sides; the cases are this repository's corpus only; the inputs the
lint reaches outside `corpus.Env` (`os.Executable`, `os.Getwd`, `bash -n`, the batch list) are covered by the run
inputs and the key, and a new direct OS call in the lint would not be seen by the recorder.

## Known limits, deferred

- Windows: LockFileEx for writers, whole-file reads instead of mmap; the stat signature exists on linux and darwin.
- A query API over the graph; the per-record edges (`has_task`, `links_to`, `locks_test`) are not written, since in a
  shared group every record depends on the same set.
- A lint that starts reading the outside around `corpus.Env` would escape the recorder; the drift checker's list of
  direct OS calls is the place to hold that.
- Found, not fixed (outside this PoC): in `--batch` the writer reads the survival note through the run's cache, so
  each record's update starts from the first read and the note ends with one record (seen: 1 record after a
  137-record batch).
