# adr-lint Go port: index

Up: `docs/port/README.md`. Sources: `plugin/bin/adr-lint` (7403 lines), `plugin/lib/record.py` (4499), `plugin/lib/fence.py` (846). Leaves: `adr-lint/01..08.md` (main file by line range), `record/01..05.md`, `record/fence.md`. Fixture: `docs/port/golden/` (`run.sh`, `out/qh/` = 137 records, all exit 0). Goal: one Go binary that prints what the Python prints, byte for byte, with records checked in parallel.
- `drift-dynamic.md` | agent B | 2026-12-08 | ptr=go/drift/dynamic | dynamic drift check over per-host go test -json files: rules, boundary, where the files come from
- `fixture-provenance.md` | fixture pass | 2026-12-08 | ptr=go/**/testdata, docs/port/golden | every fixture file by file: origin (project-owned or generated) and the case it exercises
- `adr-index.md` | PoC adr-index | 2026-12-08 | ptr=go/cmd/adr-lint/index*.go, record.go | input-addressed verdict index: every Env question recorded, warm batch 2.6 s -> 0.28 s byte-identical; why a changed md or test re-lints all (fan-in), the early-cutoff next step
- `adr-crud.md` | PoC adr-crud | 2026-12-08 | ptr=go/cmd/adr, go/adrdoc, go/ixfile | the one writer of ADR structure: canonical format (667 of 683 corpus files already canonical), commands, structure graph in adr.index beside the verdicts, hand-edit guard, falsification
- `adr-state.md` | PoC adr-state | 2026-12-08 | ptr=go/cmd/adr/state.go, ready.go, plugin/bin/qh-mcp | state.nq (tracked) and claims.nq (live, shared by worktrees), atomic claims, lock-free readers, `adr state next` on adr-next's readiness, five MCP read tools
- `adr-graph.md` | PoC adr-conflicts | 2026-12-09 | ptr=go/adrgraph, go/cmd/adr/graph.go | `adr graph conflicts`: five deterministic queries (status, tests, ownership, graph, evidence) over the corpus, one finding per line with file:line and two nodes, UNPROVEN where it could not look; `adr graph candidates`: JSON pairs sharing a node for a later judge (judge deferred, contract in adr-graph-judge.md)
Every line number below is `plugin/bin/adr-lint` unless it names another file. Written 2026-12-08 after the review pass over the 14 leaves (corrections are marked "index pass" inside them).

## 1. Call graph of one run (T = pure, IO = touches the outside)

```
__main__ (7383)                     IO  exit 2 on OSError, stderr "could not run"
 main (6938)                        IO  argv, stdout, exit code
  flags: --lock-drift, --version, reject_unknown_flags (6492 IO exit), --advice-survival
  adr = Path(argv); exists / is_dir branches                         IO  fs
  read_named (record) + git_root (record, git subprocess)           IO
  recognised_as_record (record)                                      T (+stat for templates)
  tracked_or_unignored_paths (4328)                                  IO  git ls-files, ONCE, shared
  strict_from_number (6773)                                          IO  reads .quality-harness.json
  check_adr (1145-1322)                                              T over text + tracked (spec file read)
     scope_bullets, check_permanent_disposition (1033), spec_ids (720)
  tasks dir pick (candidates tasks/, ADR-n/tasks)                    IO  is_dir, glob
  per task file, in task_order:
     refuse_irregular (IO stat); terminal_task_status (T)
     check_task (1743-2188)                                          T over (text, stems, tracked) + git/fs reads
        record.py parsers: sections_of, acceptance_fence, gfm_*, VLOG/MLOG regexes (T)
        check_step_proof_map 1435, check_repeated_headings 1629, check_unterminated_fence 1649,
        check_conflict_markers 1667, check_task_path_length 1700 (T / fs)
        resolve_qualified_dep (507) IO (corpus listing)
  check_lookalike_names 2347 T; check_reachability_consistency 1323 T
  check_readme 6357, check_readme_row_widths 6375 (check_index_shape 6457 T)
  check_dag 2294 (dag_edges 2191, find_cycle 2244)                   T
  tracked_or_unignored_paths again                                   IO (same answer; list once)
  check_go_acceptance_fences 5901, check_produced_symbols 6311 (tracked_text 6290 IO git show, once)
  with errors.protected():  (evidence checks, never demoted)
     check_verification 2838, check_receipts 2790 (git show HEAD, receipts dir),
     check_test_lock 3057 (reads test files), check_task_status_vocabulary 2611,
     check_status_allows_execution 3103, check_tests_exist 5156, check_tests_can_fail 5951,
     check_mutation_evidence 3289, check_named_tests_are_run 6244
  check_file_collisions 2438, check_contract_table 2450              T
  check_enforcement 4258, check_pointers 4883 (ignored_paths 4943 IO git check-ignore),
  check_cross_record_cycles 2362 (reads sibling records), check_duplicate_number 2322
  spec coverage (7297), withdrawn-advice filter, UNLISTED_DIRECTORIES -> unproven (module global, filled at 3227)
  verdict: FAIL if errors, else UNPROVEN if unproven, else PASS     T
  print: [strictFrom] line, verdict, errors, unproven:, advice:, advice withheld:  (visible + grouped_task_findings, record.py 512/528)   IO stdout
  record_advice_survival (6619)                                      IO  WRITES <git dir>/qh-advice-survival.json every run
  exit 1 / 3 / 0
```

Findings (6691-6764) is the one collector: `append` (blocks), `advise`, `unprove`, `demotion`, `protected()`; see 07.md. Output order = order of appends, so the check order above is part of the contract.

## 2. Go package cut (module `adrlint`, one package per bounded part)

Rule for every package: exported functions take one input struct and return one output struct (+ error); outside things (fs, git, env, clock, stdout, exit) come in through a wrapper interface with `Real` and `Fake`, passed in the input struct; a guard counts direct `os.`/`exec.` calls outside the wrapper package down to 0.

| package | holds | source | purity |
|---|---|---|---|
| `textx` | split_lines (CR/LF/CRLF only), Python-compatible `strip`, `splitlines` (Unicode set), `\s`/`\d`/`\w` classes, visible, clipped, code-point offsets | record.py 379, 512, 1294; adr-lint 142 | T |
| `grammar` | record grammar: _HEADING, fences (_scan, _fence_opened/_closes), sections_of (ordered map, first position, last value), header_val, frontmatter, status readers, gfm table readers, VLOG/MLOG/SHA/COVERS/STEPS regexes, receipts digests | record/01..05.md, adr-lint/01.md | T |
| `fence` | resolve_bash, bounded run, process-group kill | fence.py, record/fence.md | IO (own wrappers: Platform, Env, Exec) |
| `testlookup` | per language test-name and body extraction (Go, Python, JS/TS lexer, PHP, Rust, Swift, sh, BDD), code_only, FAIL_CALLS, lock masking and digest | record/03-05.md, adr-lint/05-07.md | T |
| `checks` | every check_*, check_task, DAG, contracts, pointers, enforcement; each `func(in) out` returns findings, never prints | adr-lint/01-07.md | T given `corpus` (below) |
| `corpus` | the shared read-only view: tracked paths, tracked_text, git show HEAD, record_files, ignored_paths, receipts dir, fs stat/read | adr-lint 4328, 4630, 4943, 6290 | IO behind interface; Fake = in-memory map |
| `report` | Findings, grouped_task_findings, verdict, withdrawn filter, survival note, gate_identity, exit code | 6691-6935, 7300-7380 | T + one writer |
| `cmd/adr-lint` | argv, flag handling, directory/not-recognised messages, wiring | main 6938-7380 | IO shell |

## 3. Parallelism

- Independent per record: nothing is shared between two `adr-lint ADR.md` runs except the survival note (see traps), so the 137-record gate runs records in parallel (xargs-style, as `golden/run.sh` does with JOBS=8). Python pays interpreter start plus per-record git calls; the Go gain is mostly per record.
- Independent per task file inside one record: `check_task` (1743) takes `(path, stems, errors, root, tracked)` and returns `(covers, info)`. Run it per file in a worker with its OWN collector copy (same `demotion`, `protected` depth), then merge collectors in `task_order` (sort by file name, code points). The merge order is the only ordering rule: findings of task k before task k+1, exactly as the sequential loop appends them. The cross-file part after the loop (duplicate ids, `infos` map, `said` set) stays sequential.
- Read once, share read-only: `tracked` (git ls-files, taken at 7068 and again at 7260 after the task loop: take once and pass), `tracked_text` (6290), the corpus index (`record_files`, `corpus_prefix`), `HEAD` blobs read by check_receipts/check_verification, the config file, `git rev-parse` results. Build `corpus` first, then fan out.
- Sequential by nature: the evidence block (needs all `infos`), DAG, contract table, cross-record cycles (one graph over all records), spec coverage.
- The one writer: `report`. It alone orders findings, groups them (`grouped_task_findings` keeps the first message's place), applies the withdrawn filter, prints, writes the survival note, returns the exit code. Checks return values; nothing else prints.

## 4. Parity traps (decision, and how the golden files decide it)

| Python behaviour | Where | Decision | Golden decides |
|---|---|---|---|
| `\d \w \s \b` Unicode in str patterns; RE2 ASCII | everywhere (01.md notes 15 sites) | default Unicode classes (`\p{Nd}`, `[\p{L}\p{N}_]`, explicit whitespace set); ASCII only where a leaf says the input is ASCII | golden has no non-ASCII digits: add a hostile fixture per class (see 6) |
| `str.strip()` / `.strip(" \t.,;:")` set, `.isspace()` incl. `\x1c-\x1f \x85 U+2028 U+2029` | 01.md 825; record `_EDGE_SPACE` | `textx.Strip` with Python's exact set | unit fixtures from `python3 -c` over all code points |
| `str.splitlines()` splits on 8 extra chars; record.split_lines does not | adr-lint 373, 951, 7134; record 1834 | one function per use, named; never `strings.Split("\n")` | per-site fixture |
| lookbehind/lookahead, backreference absent in RE2 | `_STEM_TASK_ID`, `(?<!\w)T\d+(?!\w)`, `(?<!\\)\|`, FLAG_START, `stem_task_id (?!\d)` | hand-written matcher per pattern (boundary check on neighbour runes) | unit test per matcher vs Python over generated strings |
| `$` matches before a final `\n`; RE2 `$` does not | all `^...$` row grammars | inputs are lines without `\n`: safe, assert it | n/a |
| `re.I` Unicode case folding (FAIL_CALLS, `_STEM_TASK_ID`, status words) | 07.md FAIL_CALLS | `(?i)` + Unicode-aware compare where the leaf says | hostile fixture |
| set iteration order (`set(re.findall)` in check_tests_can_fail; `sorted(set())` in js_body_can_fail) | 5951, 5096 | outcome is boolean: any order; use sorted | none needed |
| dict order: sections_of keeps FIRST key position, LAST value | record 596 | ordered map with that rule (used by implementation_paths and `Ordered Steps`) | golden records with repeated headings |
| `ast.parse` in `_python_functions` (names, first body spans) | record 1834 | open question 1 | corpus records citing Python tests |
| `re.escape`, `json.dumps(sort_keys, ensure_ascii)` in the survival note | 6619 | write the same bytes or never write | only visible with `--advice-survival` |
| code-point lengths and offsets (`len`, slices, `_excerpt`, `clipped`, `_sections` offsets) | 870, record 1294 | runes in `textx`; convert offsets at the boundary only | long non-ASCII finding fixture |
| duplicate copies of one rule: `starts_regex` at adr-lint 3371 vs record.py 2141; MLOG/VLOG fragments; `acceptance_fence` mirror (comment 238-247) | | ONE Go copy each; first prove the two Python copies agree on the corpus, else keep both under two names | diff the two over all fixtures |
| verdict line carries script name, version, plugin root with `~` | gate_identity 6868 | constants from `plugin.json`; golden token masked or paths equal | golden holds `adr-lint 3.8.85 (<repo>/plugin)` |
| `Path.resolve`, `home_shown`, symlink and drive handling | 6846 | `filepath.EvalSymlinks`; Windows drive rules only if Windows is in scope | host fixtures |
| exceptions: only OSError is mapped to "could not run" (exit 2); other exceptions are a traceback and exit 1 | 7383 | keep exit 2 for IO errors; Go panic must not be exit 1 silently: recover and exit 2 with the reason (a deliberate, documented change) | not in golden |
| subprocess `timeout=10`, env `git_read_env`, `NO_WINDOW` | record 64 | wrapper `Git.Run(ctx, args)` with the same timeout and env | n/a |

## 5. Smoke gate

1. `golden/run.sh REPO NAME OUT [LINT]` runs a lint over every `docs/adr/ADR-*.md` (depth <= 2, not under tasks/) of a repo and keeps, per record, `OUT/NAME/<rel>.out` (stdout+stderr), exit code and wall ms in `index.tsv`. Run it once with the Python lint (done: `golden/out/qh`, 137 records, exit 0) and once with the Go binary as LINT, same REPO, then `diff -r OUT/qh OUT/qhgo` excluding `index.tsv` wall column. Pass = no diff and equal exit codes. The same script and diff were also run over two corpora outside this repository; only their counts are kept (`outside.md`).
2. Wall time: `index.tsv` column 3, summed, Python vs Go, same JOBS; one run per variant (test budget). Report both sums and the max per record.
3. Output order: every printed list is built from ordered appends (findings), `sorted()` (withheld names, directory records, survival by `-runs`, stable), or `task_order`. Where Python iterates a set or glob it sorts first (`sorted(adr.parent.glob("*.md"))`, `sorted(...)` of nested dirs); Go must sort the same keys, by code point, never by locale or case folding. Parallel workers merge in `task_order`; nothing prints from a worker.
4. The golden set is all PASS: it proves no false alarms, not that findings match. Before the port is trusted add negative fixtures: mutate the corpus (`mutation-audit` style: delete a Verification Log row, break a sha, rename a task) and keep Python's FAIL output as golden. Without them 137 x exit 0 is a weak gate.
5. Survival: golden runs omit `--advice-survival`; set `QUALITY_HARNESS_STATE_DIR` to a scratch dir in both runs so neither touches `.git`.

## 6. Port order (each step = one task with its fixture; leaves first, parallel where independent)

1. `textx` (strip, splitlines, classes, visible, clipped, split_lines). Fixture: every code point 0..0x10FFFF through Python vs Go.
2. `grammar` core: _HEADING, _FENCE, _scan/sections_of, header_val, frontmatter. Fixture: all 137 records + hostile (fence inside fence, CR line ends, repeated heading).
3. `grammar` rows: gfm table readers, SHA/COVERS/STEPS/MS fields, VLOG/MLOG regexes, status readers. Fixture: every Verification/Mutation Log row in the corpus + generated near-misses.
4. `corpus` wrapper + `Fake`, then `report` (Findings, grouped, verdict, survival). Fixture: hand-built finding lists.
5. `checks` that need only text: readme, dag, contract table, lookalike names, status vocabulary, permanent disposition. Fixture: task and ADR files from the corpus.
6. `testlookup` per language, one task per language (Go first: the corpus). Fixture: test files written for this repository, one per construct (`fixture-provenance.md`).
7. `checks` with git/fs: receipts, verification, test lock, pointers, enforcement, cross-record cycles. Fixture: `Fake` corpus plus the real repo.
8. `fence` (run, kill) behind wrappers; only if the Go binary runs fences at all (adr-lint only RESOLVES bash and parses; adr-verify runs them, check record/fence.md for who calls what).
9. `cmd/adr-lint`: flags, directory and not-recognised messages, exit codes; then the golden diff and the timing.

## 7. Open questions (recommendation first)

1. `ast` in `_python_functions` (record 1834), the only dependency on a Python parser. Recommend: do not port it; handle Python test files with a small `def`/`async def` scanner by indentation, then compare names and spans with Python over the corpora; keep Python behind a wrapper only if the scanner disagrees. Alternative: call `python3` through the wrapper (slow, defeats the port).
2. Output compatibility. Recommend: identical bytes including the `adr-lint <version> (<root>)` token (plugin.json read at runtime), so no consumer changes. Alternative: a new banner and a masked golden.
3. Survival note (`qh-advice-survival.json`). Recommend: keep writing it, same bytes, same atomic write, so Python and Go share counts. Alternative: drop it for the port, losing ADR-037 measurement.
4. Unhandled exceptions. Recommend: Go maps every unexpected panic to exit 2 and a "could not run" line (Python prints a traceback, exit 1, which the source comment calls a defect). Alternative: mimic exit 1.
5. Windows. Recommend: Linux and macOS first; Windows drive and `taskkill` branches (fence.md) in a later task, with the wrappers already shaped for them.
