# adr-lint Go port: what runs concurrently, what is shared, what is serial

Up: `docs/port/00-index.md`. Yardstick: `docs/port/our-rules.md` sections 6-7 (split at a real boundary, shards share no state, one writer for whatever joins them, read once and share read-only). Reason for the port: Python does everything on one thread; the gain is concurrency.
Line numbers: `plugin/bin/adr-lint` at a42478a4 (7443 lines). The leaves (`adr-lint/08.md`, `00-index.md`) quote an older file (7403 lines; main at 6938 there, 6978 now; UNLISTED_DIRECTORIES 3234/3227 there, 3274/3267 now): re-pin every line before a task cites it.

## 1. Two runs, two shapes

| run | what | unit of parallelism | source |
|---|---|---|---|
| one record | `adr-lint ADR.md` (main 6978-7420) | task file, then evidence per task, plus the shared reads | 00-index.md 3 |
| corpus run | every record of a repo (`golden/run.sh`: one Python process per record, JOBS=8 via xargs) | record | golden/run.sh:20-21 |

The corpus run is where the money is. Per record and per process Python pays: interpreter start; two `git ls-files` (4368; called at main 7108 and again 7300, in `check_adr` 1168, fallbacks 4169 and 4935: up to four listings); `tracked_text` = read of EVERY tracked file (6330-6347, called eagerly at 7306); `record_files` = read of every `.md` in the corpus (4670; the `_corpus_record_number` lru_cache at 4621 is per process, so it never helps across 137 processes); `check_cross_record_cycles` = read and parse of every task file of every record (2363-2420). All of these are functions of the repo, not of the record: in one Go process they are computed once and shared (items 3, 6, 17, 23 below). 137 records x (all tracked files + all task files + all records) is the quadratic part. This is a hypothesis from reading the code, not a measurement: section 7 says how to confirm it.

## 2. Every unit of one record run

C = CONCURRENT (independent; the key is given), S = SHARED READ-ONLY (computed once, read by all), X = SERIAL (the reason is given). "S built by C" = the builder fans out per key, its product is S. Mutable globals are in section 3.

| # | unit | class | key / reason | source |
|---|---|---|---|---|
| 1 | argv, flags, `--version`, `--lock-drift`, directory / not-found / not-recognised branches | X | one decision tree that prints and exits; cheap | 08.md main steps 1-9 |
| 2 | git root, `read_named(adr)`, `recognised_as_record` | X | gate of everything after it; one read | 08.md steps 8-9 |
| 3 | `tracked_or_unignored_paths` (two ls-files) | S | `corpus.Tracked()` is a sync.Once; its two git calls already run as two goroutines | go/corpus/corpus.go:47-84; adr-lint 4368 |
| 4 | basename index over the listing (`_tracked_by_basename`) | S | built once from `Tracked().Paths`, immutable (replaces the id()-keyed global, N2) | 3271-3285 |
| 5 | config read (`strict_from_number`, `.quality-harness.json`) | S | `Corpus.ConfigGet`; one read per repo | go/corpus/corpus.go:111-128 |
| 6 | corpus record index (`record_files`, `_corpus_record_number` per file) | S built by C | build: one read per `.md`, key = file; product: one immutable (path, number) list in git order | 4670, 4621-4668 |
| 7 | `check_adr` (record text, spec file read) | X | one record, one text; runs first because the strictFrom demotion and `spec_file` feed later steps | 1145-1322 |
| 8 | task-file listing, `refuse_irregular`, `task_order` | X | an ordered list; the order is the contract (sort by code point) | 08.md steps 14-16 |
| 9 | read each task file (`read_named`) | C | key = task file; results go into one immutable text cache (S) reused by `check_task`, lookalike, lock inputs and the cross-record graph | 7257; 08.md step 18 |
| 10 | `check_lookalike_names` | X | needs the whole name list (pairs); tiny | 2348, 7232, 7330 |
| 11 | `check_reachability_consistency(task_files)` | X | needs the whole list; cheap | 08.md step 17 |
| 12 | `check_task` per file | C | key = task file. Own `Findings.Fork()`; stems, tracked, root read-only; returns (covers, info). The largest pure work of a record | 1743-2188; go/report/findings.go:48 |
| 13 | join: merge of worker findings, `all_covers |=`, `infos` first-wins, `declared`, `said`, the "could not tell which file is" errors | X | cross-file; order = `task_order`; the only writer of `infos` | 08.md steps 18-19 |
| 14 | `check_readme`, `check_readme_row_widths` | X | one README, cheap; reads only `stems`, so it may overlap item 12, its findings go in a fixed position | 08.md step 20 |
| 15 | `check_dag(infos)`, `dag_edges`, `find_cycle` | X | one graph over all infos (needs 13) | 2295, 2191-2294 |
| 16 | `check_go_acceptance_fences`, `check_produced_symbols` | C then X | per-task loops (key = task id) over infos; merge in task order | 7300-7306 |
| 17 | `tracked_text` (concatenate every tracked file) | S built by C | build: read each tracked file (key = path), concatenate in `Tracked().Paths` order, size cap 4,000,000, skip on OSError (6339-6346); product: one string | 6330-6347 |
| 18 | evidence block under `Protected`: verification, receipts, test_lock, status_vocabulary, status_allows_execution, tests_exist, tests_can_fail, mutation_evidence, named_tests_are_run | C per task, X as a set | each loops `for tid in evidenced_task_ids(...)` (5196, 5991): bodies are independent given S, but they need ALL infos, so they start after 13. The nine checks merge in the Python order, tid order inside each. `Protected` depth is copied into every fork | 7307-7317 |
| 19 | `git show HEAD:path` (receipts, verification, committed lines) | S | `Corpus.ShowHead`: one `sync.Once` per path, concurrent callers of one path wait on it | go/corpus/corpus.go:94-108; 2825-2873 |
| 20 | test files: read, `code_only`, `test_body`, name extraction | S built by C | key = test file path; one parse per file, shared by tests_exist, tests_can_fail, test_lock, named_tests_are_run (Python re-asks through lru_cache: 6156 scans, 2538 distinct on a 258-task record, comment at 5558) | 3228, 5412, 5558 |
| 21 | `check_file_collisions`, `check_contract_table` | X | over infos / stems; cheap | 2439, 7318-7319 |
| 22 | `check_enforcement`, `check_pointers` | C per pointer, X as a set | key = pointer: existence/tracked test is pure over S; the one `git check-ignore` batch (4983) is S; findings merged in pointer order | 4298, 4923-4982 |
| 23 | cross-record edge graph: read every task file of every record, parse Depends-on | S built by C | key = task file of ANY record. The edges are a function of the repo, not of the asking record: build once per run; Python rebuilds per record | 2363-2420 |
| 24 | `find_cycle` over the union | X | one graph; cheap once edges exist | 2420-2426 |
| 25 | `check_duplicate_number` | X over S | a lookup in the record index (item 6) | 2323-2346 |
| 26 | spec coverage (`spec_ids(spec_file) - all_covers`) | X | needs the union of all task covers (13) | 7332-7340 |
| 27 | withdrawn filter | X | owner = first name in dict insertion order (13) | 7353-7361 |
| 28 | UNLISTED_DIRECTORIES -> `unproven` | X | printed in first-met order; see N1 | 7362-7364 |
| 29 | verdict, `grouped_task_findings`, `visible`, printing | X | the one writer; first-position grouping needs the final ordered list | 08.md steps 28-32 |
| 30 | survival note read-fold-write | X | read-modify-write of one file per git dir on every run (6659-6730; 08.md 33a); two writers lose a fold even with the atomic replace | 7405-7408 |
| 31 | exit code | X | derived from 29 | 08.md step 35 |

Counts by main class, each row once: CONCURRENT 5 (9, 12, 16, 18, 22) + builders of shared data 4 (6, 17, 20, 23) = 9 rows with a fan-out; SHARED READ-ONLY products 8 (3, 4, 5, 6, 17, 19, 20, 23); SERIAL 18 (1, 2, 7, 8, 10, 11, 13, 14, 15, 21, 24, 25, 26, 27, 28, 29, 30, 31); MUST NOT 8 (section 3). Rows 6, 17, 20, 23 are counted in both fan-out and shared.

## 3. MUST NOT: mutable globals and shared mutable state (Python), and the Go replacement

| # | what | where | why it breaks | Go |
|---|---|---|---|---|
| N1 | `UNLISTED_DIRECTORIES` list, extended at the end of `resolve_test_file`, read in main | 3274, 3267, 7362 | process-global; its ORDER is printed; parallel workers change order and dedupe | a field of the per-record run; each worker returns its own unlisted list; merge in the Python order (task order, then check order), dedupe keeping the FIRST position (`if d not in`) |
| N2 | `_BASENAME_INDEX` keyed by `id(tracked)` | 3271, 3280-3285 | an id() key is only valid while the object lives; a global map written by workers races | immutable field of `corpus.TrackedOut`, built inside `Tracked()`'s Once |
| N3 | `lru_cache` on pure helpers: `_corpus_record_number` (4621), `code_only` (5558), record.py 393, 1169, 1221, 1229, 1833, 1957, 2318, 2765, 3596 | adr-lint, record.py | hidden globals; a bare Go map would race; `maxsize` 8-32 means eviction changes cost, not answers | pure function plus an explicit per-run memo with a `sync.Once` per key (the `showEntry` shape, corpus.go:23), or recompute; no package-level map |
| N4 | `withdrawn_tasks` dict, `.clear()` at 7222 | 7154, 7222, 7256 | insertion order picks the owner of advice (7356) | local to the run; written only by the join (item 13) |
| N5 | one `Findings` appended from several places | 6731, go/report/findings.go | output order = order of appends | never share a collector between goroutines; `Fork()` per worker, `Merge()` in key order only (findings.go:48-58) |
| N6 | `with errors.protected()` depth | 7307 | a depth counter on the collector; a worker started inside it must inherit it | `Fork()` copies `protected` (findings.go:49-51); test: a forked finding is not demoted |
| N7 | `sys.argv` rewritten (`pop`, `del`, reassign) | 08.md steps 1, 6 | process-global argument state | parse once into an input struct; nothing reads argv again |
| N8 | `print`/stderr from inside a check | 08.md "Output format" | interleaves under concurrency | checks return findings; only `report` writes |

## 4. The shape of the Go run, as a pipe

```
read once:   argv -> record text -> corpus.Tracked() [2 ls-files in parallel] -> config
             shared builders, each its own goroutines, each written once (sync.Once):
               record index (read every .md)      tracked_text (read every tracked file; lazy)
               task-edge graph (every record's task files)      test-file index (per path, Once)
per record:  check_adr -> ordered task list
  pool(N=cores) -> check_task(file k) with Fork() -> slot[k]                    (C, key = task file)
  join, one goroutine: for k in task_order { Merge(slot[k]); infos, covers, declared, said }   (X)
  serial cheap: readme, dag, file_collisions, contract_table, lookalike, reachability
  evidence: Protected{ nine checks in the Python order; inside each, pool over tid with Fork() -> slot[tid] }
  pool over pointers -> slot[i] -> merge in pointer order
  cross-record: find_cycle(shared edges); duplicate_number(shared index); spec coverage; withdrawn filter; unlisted
one writer:  report.Render(Findings) -> stdout; survival note (one writer); exit code
corpus run:  the per-record block above is one more pool, key = record path; the shared builders are NOT per record
```

N = `runtime.NumCPU()` (32 logical cores on this box; golden used JOBS=8). The record pool and the task pool share one semaphore so goroutines doing CPU work stay at N: one worker queue, not a pool per record. A worker never writes a shared structure; it returns a value into its own slot.

## 5. Where the Python output order is reproduced, and how

Rule: a finding is positioned by a key known BEFORE the work starts, never by completion time: a slice with one slot per key, filled by the worker, read in key order after the join (`slots[k]`, not channel receive order).

| output | the Python order | how in Go |
|---|---|---|
| findings of `check_task` | per task file in `task_order` (name, code points), each file's own appends in its check order | slot = position in `task_order`; `Merge` in index order (findings.go:53) |
| cross-file errors (duplicate id, "could not tell which file") | in the loop body after the file that creates them, then the `declared` pass (08.md 18-19) | the serial join emits them while merging slot k, then the `declared` pass |
| evidence block | the nine checks in the order 7307-7317; inside each by `evidenced_task_ids` order | slot per (check, tid); merge by (check index, tid index) |
| `check_pointers` | pointer order in the record text | slot per pointer occurrence, merge in order |
| grouped output | `grouped_task_findings` keeps the FIRST message's place (record.py 512/528) | grouping on the final ordered list by the one writer, never on partial lists |
| `Blocking` / `Advice` / `Unproven` | three separate ordered lists | Merge appends each list in order (findings.go:54-56); never interleave |
| withheld advice, survival lines | `sorted(withheld)`; `sorted(survival, key=-runs)` stable | sort in the writer (stable) |
| corpus run files | one `.out` per record, `index.tsv` sorted by path (golden/run.sh:24) | the record pool fills `slots[i]` (i = index in the sorted record list), a record's text is built whole in its own goroutine, the writer emits in i order |

Proof, once: run the Go binary with N=1 and N=cores over the 137 records and `cmp` the outputs; they must be byte equal and equal to Python. To show the test can fail: make `Merge` take completion order and see the cmp fail on a multi-task record.

## 6. Cross-record checks and when they run

| check | needs | runs | cost shape |
|---|---|---|---|
| `check_duplicate_number` (2323) | record index | after its own record's pool, on the shared index | O(records) per record |
| `check_cross_record_cycles` (2363) | edge list over all records' task files | waits on the shared builder's Once; started early beside the first per-record work | build O(all task files) once; Python repeats it per record |
| `check_lookalike_names` (2348) | this record's task names + adr name | serial inside the record | tiny |
| spec coverage (7332) | all covers of this record | after the task join | tiny |
| `check_pointers` resolve (4923, `resolve_qualified_dep` 507) | tracked listing, record index | after the record text is read | O(pointers) over S |
| survival (6659) | the record's final advice list | last, one writer | one file read-modify-write |

A cross-record result is the same for every asking record: compute the shared part once, filter per record at the end. No check needs two records linted at the same moment, only the shared builders finished.

## 7. What to measure, and the one serial point

1. Python wall vs Go wall on the 137 qh records: `golden/run.sh REPO qh OUT` with Go as LINT, one run per variant (00-index.md 5.2). Python numbers on file: `golden/out/qh/index.tsv` = 137 records, 171.7 s summed wall at JOBS=8, median 1.10 s, p90 1.90 s, max 3.3 s; `open.md:26` quotes 159.4 s summed CPU (2026-12-08): two figures for one corpus, state which is compared. Report both sums, the max per record, and the wall of the whole corpus run (the number that matters). Two outside corpora: same script.
2. Cores sweep, one point each, not repeated: Go corpus run with N = 1, 2, 4, 8, 16, 32. Expected: near-linear while records are the pool (137 >> cores). The summed work should already drop at N=1 because shared builders run once instead of 137 times; confirm the hypothesis of section 1 with one `cProfile` of one Python record (10 s). Beyond that Amdahl: the serial part is the shared-builder phase plus the writer.
3. The one serial point that caps the speed-up: the SHARED BUILDERS phase, above all `tracked_text` (item 17) and the cross-record task-file reads (item 23): every record waits on them and they read O(repo) bytes. Second, the single stdout/index writer and the survival-note writer (item 30), O(records) and tiny. Mitigation in order: build them per file in parallel; start the record pool on work that does not need them (`check_adr`, tasks, DAG: `tracked_text` is read only at 7306, the cross-record check only at 7328); make `tracked_text` lazy (only `check_produced_symbols` uses it; Python computes it eagerly). Parity trap: laziness must not change an answer; the `if not tracked: return None` and the size/OSError skips (6339-6346) are part of the result.
4. A lone `adr-lint ADR.md` is capped by the serial prefix (listing, `check_adr`, the join, the DAG) and the longest task file; expected modest. Its win is no interpreter start and one listing instead of up to four.
5. Count `git` processes per record once: Python >= 6 (up to four listings, check-ignore, show calls); Go 2 per corpus run plus show/ignore once.

## 8. Open questions (recommendation first)

1. Corpus mode in one Go process (`adr-lint --corpus DIR`), with the single-record CLI byte-identical. Recommend yes: the golden diff is per record, so output is unchanged; without it the cross-record work repeats per record and the cap in 7.3 stays.
2. Survival note in a corpus run: one writer after the pool, folding each record's advice in sorted record order, same bytes as 137 sequential runs. Recommend yes, but check first that the fold at 6659-6730 is order-independent for distinct records (not read to the end here).
3. Lazy `tracked_text` (7.3): enable only after the golden diff shows no change.

## CQRS shape of the run
Query side: the read models (tracked index, file cache, record index, test-file index, cross-record edge graph) are built
once and then only read by the N workers. Command side: workers emit findings as commands (each with its sort key) to ONE
writer that owns stdout and the survival note and orders the bytes as Python does. The MUST-NOT globals above become fields
of a read model or of the writer, never package state.
