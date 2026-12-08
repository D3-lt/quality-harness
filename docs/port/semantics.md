# Semantics of the tools: rule changes with their invariants

Up: `docs/port/00-index.md`. Written before the code (our-rules.md section 4: words, why, invariants first).
Owners: `plugin/bin/adr-lint` (the two helpers and their call sites), `plugin/bin/adr-verify` and `plugin/lib/record.py` (they write rows only; they gate nothing, so they need no change).

## 1. A task is done with a mutant only when it changed non-test code

Why: the mutant proves a fence can fail by breaking the mechanism. A task that changed only tests has no
mechanism to break; asking for one makes the proof about the test breaking itself.

Rule, exactly: `task_needs_mutant(text)` is true unless the task has at least one Affected Files data row
(a row with a backticked path) and every such path is a test path. A test path is: any directory part named
`test`, `tests`, `__tests__`, `spec` or `specs`, or a file name that matches `*_test.*`, `*.test.*`,
`*.spec.*`, `test_*` or `test-*`. A task with no data row, or with one non-test path, needs a mutant
(unknown means required: the exemption is proven from the table, never assumed). Docs, config and scripts are
non-test files and need one.
Where it acts: `check_mutation_evidence` skips a task for which `task_needs_mutant` is false. Nothing else
changes: a test-only task that has a `mutant killed` row is still valid; a code task still needs one bound
to the current Acceptance digest.

Invariants:
- I1. one helper decides it; no second copy of the path test.
- I2. an empty or unreadable Affected Files table never exempts.
- I3. one non-test row among test rows still requires the mutant.

## 2. LANE: poc and LANE: hotfix tasks are not checked for done, and cannot be done

Why: a PoC ends "waits main" (lane-poc); it carries no Proof map, no Verification Log, no mutant. The
checks for those would only fail it. A done mark on it would claim the READY gate, which it never passed.

Rule, exactly: `task_lane(text)` reads the FIRST line of the task file, case-insensitive,
`LANE: poc` or `LANE: hotfix` (surrounding spaces allowed); anything else, including `LANE: ready` or no
lane line, returns none, and the task is a normal READY task. For a task whose lane is poc or hotfix:
- the Proof map cross-check, the Verification Log done checks, the Mutation Log check and every other check that
  starts from `done_task_ids` or an exit-0 row (`evidenced_task_ids`) skip it;
- one blocking error replaces them when the task is claimed done (README row or its own `**Status:** done`):
  `<file>: <tid> is in lane <lane> and is marked done; a PoC ends "waits main", only the READY lane reaches done`.
Invariants:
- I4. the lane is read from line 1 only; a `LANE:` line elsewhere changes nothing.
- I5. a lane task that is NOT claimed done produces no error from these skipped checks.
- I6. one helper reads the lane; skips and the error use it.
- I7. the section checks (required sections as advice, Acceptance fence form) still run: lane skips done/evidence only.

## 3. Sites (grep 'mutant killed|Proof map', 20 hits)

Decision sites changed: `adr-lint` check_step_proof_map call (1758), evidenced_task_ids (3114), check_verification
(2838), check_mutation_evidence (3289). The other 16 are comments, messages, a regex that reads rows
(MLOG_RE 266, adr-verify 2543/2608 write them) or the Proof map parser itself: read, unchanged.
