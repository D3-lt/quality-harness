---
name: adr-execute
description: Execute an active Accepted ADR task-by-task, and record the tool-written evidence that a task is finished. Use when the user invokes `/quality-harness:adr-execute` with an active ADR path, asks to implement an accepted current decision, or asks to mark a task done, tick off a task, update a task's status, or record that work passed — marking done without `adr-verify` is the one thing this skill exists to prevent. Do not execute archived, superseded, withdrawn or Proposed records (a Draft runs only in `lane-poc`); retire records with `adr-retire`.
---

# ADR Execute

**Resolving `${CLAUDE_PLUGIN_ROOT}`.** Paths below use it. If it reaches you as
literal text rather than a directory, this skill was loaded under its bare name
from a personal skills directory — which is not a plugin, so the placeholder is
never substituted there. Run `qh-root` and use what it prints in place of it.

Implement an accepted ADR task-by-task. Use the harness's built-in todo/task tracking (TodoWrite where available, otherwise TaskCreate/TaskUpdate) instead of writing heavy markdown artifacts to disk. Keep execution lean and direct; the executable gates (`adr-lint`, `spec-verify`, task acceptance commands) carry the rigor.

## Lanes

The coordinator writes the lane on the first line of the task file. FIX/PoC: `lane-poc`. HOTFIX: `lane-hotfix`.
READY: this skill in full. Preconditions, ceremony, the Verification Log, review and the mutant bind the READY
lane only; a PoC starts with the red test and ends "PoC result: works / fails how; waits main". The test budget
is in `quality-policy` ("Test budget"): this skill follows it and does not restate it.

## Preconditions (READY lane)

These bind the READY lane only. A PoC runs on a Draft record and starts with the red test.

Check these before starting. They are what a plan needs to be executable, not a barrier: run them,
read what they say, and fix what is real. If something cannot be fixed here — the decision is wrong,
the plan contradicts the code, a section is missing that only the author can supply — say so plainly
with the output, and say what you propose instead. Executing anyway is a decision you are allowed to
make; making it silently is not.

- ADR exists in the active corpus, is linked by its active catalog, and `Status` is `Accepted` (READY lane; a PoC may run on a Draft).
  A path under an archive whose `README.md` says `Lifecycle: Frozen historical ADR records` is
  historical evidence, never an executable plan. If new implementation is required, write a new
  active ADR that links the archived decision.
**Adopting these gates on a corpus that predates them.** A repository whose records were written
before this harness will light up on every one of them, and a gate that fails on day one over
history nobody is changing is a gate people turn off. Put `{"strictFrom": "ADR-0012"}` in
`.quality-harness.json` at the repository root and records numbered below the cutoff report their
content findings as advice instead of blocking — the shape of history is allowed to be imperfect.
The evidence chain is never demoted: a task marked `done` still needs a tool-written exit-0
Verification Log entry whatever its number, because that is the claim the corpus exists to make.
The verdict line says `[strictFrom] …` whenever it is in effect, so a demoted PASS is never
mistaken for a clean one.

**A fence that legitimately takes longer than half an hour.** The same file takes
`{"fenceTimeout": 3600}`, in seconds. Without it, a fence that runs past the thirty-minute default
records `UNPROVEN` unless whatever launched the gate exported `QUALITY_HARNESS_FENCE_TIMEOUT`.

The environment variable still wins where both are set: it is a per-RUN override and the suite's own
seam, while the file is your project's standing answer. ⚠ A value that is not a positive number of
seconds is REFUSED and said on stderr rather than honoured — a typo must never silently disable the
bound, because that restores the hang it exists to catch.

**A fence that takes an hour: run it once, in the background.** `adr-verify <task.md> --background` starts the
fence detached and returns at once, naming the run and a log file. The run is bounded by `fenceTimeout` and writes
its Verification Log row, and its receipt, when it ends, so evidence that took an hour is never run by hand and
then again by the tool. The session is told by the log, not by the call: arm a `Monitor` on the log file for the
line `BACKGROUND run <id> ended: exit N`, which comes after the row is written. Read the row before relying on it.
A fence that exits 0 on a tree whose HEAD or tracked files moved while it ran is written `UNPROVEN`, as a failure;
a fence past its timeout is written `TIMED OUT`, exit 124; a second `--background` on the same task is refused
with the running id. Do not edit tracked files while it runs: that is what moves the tree. It combines with
`--steps` and `--cwd` and with nothing else.

**Naming your project's check.** The same file takes `{"check": "<command>"}`, and it answers before
every rung that would otherwise infer one from a manifest. Declare it when the inferred command is
wrong or cannot discriminate — a suite that needs a container, a runner whose bare invocation is red
on a clean tree, a monorepo where the root manifest is not the thing to run. A command that is red
without your change carries no information about your change, so a project that knows its own answer
should say it here rather than let the tool guess. Anything that is not a non-empty string is
ignored and the inferred rungs still answer. Write it in POSIX shell syntax: `qh-check` runs it with
`/bin/sh` on POSIX and with Git Bash on Windows (`CLAUDE_CODE_GIT_BASH_PATH` names one explicitly),
never with cmd.exe. A Windows machine with no bash gets "could not start" and exit 127, not a verdict.

- READY lane, once, after the record is corrected to how it really works: run `adr-lint <adr.md>` and paste the run. It mechanically checks template conformance,
  shell-command acceptance, TDD step 1, README↔task-file consistency, and spec coverage. A finding
  here is nearly always a real gap in the plan — the cheapest moment to close it is before the first
  task. If you execute past one, name which finding and why it does not apply.
- READY lane: when the ADR's `Spec:` header names a file: run `spec-verify --spec <spec>` and paste the run
  (every covered fact should have a committed, collectable test). A fact with no test is a fact
  nothing will prove; say which, rather than discovering it at acceptance.
- In the READY lane, work is represented as a sibling `tasks/` directory with task files and `README.md`, at every size: inline tasks cannot hold tool-written evidence (`adr-write` §Task Layout by Size). A PoC needs one task file at most.
- Wave table in `tasks/README.md` is required only for >5 tasks; 4–5 tasks use flat sequential order.

**Ask what already governs the code you are about to touch** (a READY-lane read step; a PoC reads the code it touches). Run `node
${CLAUDE_PLUGIN_ROOT}/scripts/adr-context.mjs <path>...` for the task's Affected Files. It answers
from this repository's own corpus — which accepted decisions are authoritative over those paths, and
which superseded or withdrawn records decided against something there. The second half is the one
that saves work: re-proposing an approach the team already killed is invisible from the code alone.
It is read-only, cannot fail, and says nothing when the corpus has nothing to say. The same answer
arrives unprompted the first time you edit a governed file in a session.

**Recall before you start.** Recall lessons about this stage ("adr execution", "gate that cannot
fail", the subsystem you are about to touch) through the team-memory MCP the host provides, if any;
say so when there is none. This skill is the stable process; the memory store is where the process
learns, and a lesson filed by any session last week applies to this one without anybody editing
this file.

**Scout the task you are starting and its `Consumes`, not every sibling; a sibling is read when its own start comes.** A
task file is a snapshot of what its author believed when they wrote it, and an accepted ADR can be
invalidated by a *different* accepted ADR that shipped first. Read this task's and its Consumes' Ordered
Steps and Invariants against the code as it stands now, and look specifically for:

- a step that assumes behaviour a sibling ADR has since changed (this is the common one, and it
  surfaces only when two ADRs are executed in the same area);
- a `Consumes` naming a contract that no longer exists;
- an Affected Files table that predates a refactor and cites the wrong file or a dead line number;
- a step requiring real data — a corpus, a live service, recorded traffic — while the Acceptance
  fence is hermetic. **That combination is invisible to the gate**: the command passes while the
  task's actual requirement goes unmet. Say so before starting rather than discovering it at
  sign-off.

Executing a task written against superseded behaviour is how a contradiction gets into the code with
every gate green.

## State Management (todo tracking)

Do not write `.adr-execute/` JSON or Markdown artifacts. Track the entire execution state with the
harness's todo/task tool (TodoWrite where available, otherwise TaskCreate/TaskUpdate).

**Exception — the task file's `## Verification Log` section:** it is written by
`adr-verify <task.md>`, never by hand. The tool runs the Acceptance fence, appends
the entry (date · git-sha · exit code · displayed command · full-fence SHA-256) itself, and exits
with the command's code. The digest binds evidence to the fence it was taken against, so
changing the Acceptance command invalidates every entry recorded under the old one — that is what
it proves, and it is worth having.

**What it does NOT prove is that a command ran.** The digest is a pure function of text already in
the task file, so anyone holding the file can compute it; a local gate reading local files cannot
distinguish a run from a transcription, and no version of this will. Hand-typed entries in the
right grammar have driven a task from `pending` to `done` past `adr-lint` at exit 0 with no command
executed. What the pipeline does is raise the COST —
`adr-lint` rejects any entry off-grammar, refuses a digest-less row that is not already committed,
and requires a killed mutant beside the pass — so forging costs about as much as complying. Read a
`done` as "evidence was recorded in the shape a run produces", never as "a run happened". A
completed task with an empty Verification Log violates the global anti-pattern list; this is the
one on-disk write the no-artifacts rule does not cover.

The Verification Log row is a READY-lane requirement. A PoC writes no log.

Three properties of a row are deliberately not checked (ADR-088). A row's sha is not looked up in
git: the lookup fails on every honest row of a shallow or rebased clone, and a forger defeats it by
copying any real sha. A repeated row is not flagged: `adr-verify` has written duplicates itself.
Row dates are not ordered: no reader reads rows in date order, so a reorder changes no verdict. What
IS checked is the sha's width: in a SHA-1 repository a sha over 40 characters is off-grammar.

1. Run `adr-next <ADR.md> --all` for the authoritative state. It computes readiness from the task
   files themselves — `Depends-on` plus the `Consumes`/`Produces` contract edges, the same edges
   `adr-lint` builds its DAG from — and counts a task done only when its Verification Log holds an
   exit-0 entry whose `acceptance-sha256` matches its current Acceptance fence, or, for a
   human-observed Acceptance, a sign-off whose note is not read as a stop (step 4). `tasks/README.md` is
   a derived index: read it for the wave grouping, but where it disagrees with `adr-next`, the task
   files win and the README must be regenerated.
2. Create a Todo list where each task is an item. Prefix items with their wave (e.g., `[Wave 1] T1: <Goal>`).
   Take the next item from `adr-next <ADR.md>`. It shows the task's goal as «…» and the first line of
   its Acceptance fence for display only (sanitised and shortened: read the fence in the task file),
   plus the exact `adr-verify` invocation that runs the fence as written and records it.
3. Several agents on one corpus, using `node "${CLAUDE_PLUGIN_ROOT}/scripts/native-cli.mjs" adr` for the commands below: take work with
   `adr state next --agent <name>`. It claims one ready task by adr-next's readiness (no two agents get one task) and
   prints its path, Acceptance and what proves it done. Work it through the pipeline below; once `adr-verify` has
   recorded the evidence, `adr state next --agent <name> --done <ADR-N/Tn>` hands it back and takes the next. An
   unverified task hands out nothing. Exit 3 means nothing is ready: stop and report the reason it prints.

## Execution Pipeline

Execute tasks wave by wave. For each task in the current wave:
**Name the task file once, and chain what follows.** A task is edited, its fence run, and its
evidence recorded — three steps against ONE file, and doing each in its own turn is where this stage
spends time a user notices. Set the path once and reuse it, so the wrong task file cannot be typed
into the middle of a sequence:

```bash
T=docs/adr/<record>/tasks/<task>.md
# ...make the edit set for this task in one plan, then:
python3 "$CLAUDE_PLUGIN_ROOT/bin/adr-verify" "$T"
```

When several tasks in a wave are ready to record at once, name them all in one call:
`adr-verify "$T1" "$T2"` runs each fence in order and records each task's own row exactly as a single
call would, with every output line prefixed by its task. A failing fence does not stop the next
task, the exit is the first non-zero one, and a mistyped or repeated path refuses the whole call
before any fence runs. It is for plain recording only, never with `--mutant`, `--human` or `--relock`.

Run the project's required check at the scope the change needs. `qh-check` is an optional
runner that records its observation for status and reports; hooks never require it (ADR-130).
`adr-verify` already runs the task's Acceptance fence, so avoid running that fence twice.

No test runs while coding, except the one red run. Run the touched packages and the root rules once at task end
(the budget in `quality-policy`).

⚠ **Chaining is for what does not need a decision between steps.** The check and the evidence run
belong together — `adr-verify` runs the fence itself and records what it observed, so nothing is
saved by watching it twice. **The Red step is NOT part of that chain**: you have to see the test
fail before writing the code that makes it pass, and a chain that runs both hides the one observation
the step exists for.

⚠ **Never chain a commit onto a check.** `<check> ; git commit` reports the exit status of the
COMMIT, so a failing gate sails straight into history — and `<check> && git commit` is right only if
you then read the result. Both spellings have put a red tree on `main`.


1. **Research & Plan**: Quickly read the task spec and affected files. Resolve ambiguities.
2. **Red**: Confirm the failing test(s) for the task's `Covers:` IDs exist and fail (Ordered Steps
   step 1). No production code before a red test (a bug: `quality-harness:debug`; budget: `quality-policy`).
   Record the red run with `adr-verify <task.md>` — the expected non-zero entry is
   the TDD-red evidence and stays in the log.
3. **Implement**: Make the necessary code edits directly, read and edited in batches (the `execution` skill's
   "Read and edit in batches"). Commit after every small step on the task branch (work in progress is fine); push and merge stay gated.

   One check belongs at the end of the task, after the code is done, not while coding. It runs only when non-test code changed; a pure test refactor proves itself by the same tests passing and relocked:

   **Prove the tests can fail: ONE mutant per task, with `adr-verify --mutant`, not by hand.**

   ```
   adr-verify <task.md> --mutant <file> [--also-restore <generated-file> ...] \
     --from <text> --to <text> --why <what this kills>
   ```

   `--also-restore` is repeatable, once per regular repository-relative output the recorded
   Acceptance fence itself materializes from the mutated source. It does not infer outputs from a
   suffix, and undeclared side effects stay outside the transaction and are not restored.
   Interrupted unknown or changed generated bytes are preserved for human reconciliation.
   Declaring a path grants the live run authority to overwrite its bytes or delete it during
   cleanup, including over a concurrent edit; declare only disposable generated outputs whose
   command-entry state should be restored.

   A mutant that needs several edits (a call site and the import it drops, two files) takes
   `--mutant-plan <plan-file> --why …` replaces the whole single-edit form (`--mutant <file>`, `--from` and `--to` together): mrw hunks
   (`@@ <path> <N|N-M|/regex/> replace|delete|insert-after|insert-before`, then body lines), every
   address read from the original file, a pattern matching exactly one line, applied whole or not at
   all, one `ok <path> <addr> <op>` per hunk, one restore transaction over every file, and a row that
   names them all. `create`/`unlink`/`rename`, the `sha=`/`lines=`/`anchor=` guards and a body line
   starting with `@@` are refused.

   Opt-in only, not a step of every task: once a plan has landed and the fence is green, `adr-verify <task.md> --inverse <plan-file>` runs it
   backwards, one hunk at a time, as `--mutant-plan` runs with their own rows: a `survived` hunk is a
   change the tests do not see (ADR-109). The original lines come from git at `--before <ref>`
   (default HEAD; `<sha>^` for a committed plan). `--break-invariants <plan-file>` does the same for
   each `## Invariants` bullet through the hunks its backticked names reach: `unguarded` is a contract
   the tests do not hold, `unread` one that names nothing the plan touched. Writing the test is yours.

   A `--mutant` run executes both fences in a worktree of the checkout, which carries tracked and
   untracked files but **no ignored one** — no `node_modules`, virtualenv or build output. A fence
   that needs one makes it itself (`npm ci` first), or the run takes `--in-place`.

    Two outcomes are not a verdict on the tests. A fence that `cd`s, or names by absolute path, an existing
    directory outside the checkout never sees the mutated copy: a survivor there is `inconclusive` (exit 4,
    "this fence never sees the mutated copy"), not `survived`, and `--in-place` is the remedy. A clean fence
    that fails in the worktree printing `Cannot find module` lacks a dependency the worktree does not carry:
    it exits 4, could-not-run, not 1 — have the fence install what it needs, or run `--in-place`. A fence that
    fails on an assertion is still exit 1.

   **If the Acceptance fence CANNOT RUN TO COMPLETION**, a mutation you performed by hand has its
   own lane — a clause whose precondition is not met, not a fence that is merely slow or needs
   docker, because on a slow fence `--mutant` still produces tool-written truth:

   ```bash
   adr-verify <task.md> --human-mutant <file> --from <text> --to <text> \
     --test <name> --test-exit <N> --why <which clause blocks the fence>
   ```

   It runs nothing, which is the premise. It refuses a `--from` that does not match exactly one
   place in the file, derives the line number from that match, and requires a non-zero `--test-exit`.

   **This does not make the task `done`.** The `done` gate wants a killed mutant carrying the
   acceptance digest of the fence it proved, and a hand-reported row has none because no fence ran.
   A task with real work, real verification and a real hand-performed kill behind an unrunnable
   fence is `partial` — record the kill, then say the task is not finished. The lane
   raises the floor, never the ceiling: if a typed row unlocked `done`, declaring a fence unrunnable
   would be the cheap path to the strongest claim in the system, resting on the one field nothing
   can check.

   Break the one mechanism the task is about (one mutant covers the task, not one per test): delete the wiring, invert the condition, alias the new
   function to the old one — and let the tool run it. The tool refuses a `--from` that is absent or
   non-unique, refuses a mutant that only changes comments, syntax-checks the mutated file, restores
   it in a `finally`, and grades the run: only `killed` is evidence. `survived` means the fence
   passed with the mechanism broken; `inconclusive` means it failed without a failing assertion
   (nothing ran, or it did not build) — a skipped mutant wearing a kill's exit code.

   Do this through the tool even when you are sure. Everything it refuses is something that was
   done by hand, believed, and wrong: an edit that silently did not apply, an assertion matching a
   config file's comments rather than its keys, a mutant that did not compile and printed
   `FAIL <pkg> [build failed]` with no `--- FAIL` line for a failure-counter to see.

   What it cannot judge is whether the mutant was WELL CHOSEN — a trivially-unique irrelevant line
   satisfies it. That part is still yours.

   **Prove the new thing is SELECTED, not merely present.** The characteristic defect is a
   capability that is finished, tested and unreachable: an arm nothing registers, a producer nothing
   calls, a config field nothing reads, a branch no fixture exercises. Unit tests cannot catch it by
   construction — they call the function directly, which is precisely what the caller is failing to
   do. Fold this into the choice of the one mutant: what line selects the new thing, and what fails if that line is deleted? If
   nothing fails, the check to write is about the selection, not the component.
4. **Validate**: Run `adr-verify <task.md>` (it runs the Acceptance fence and
   appends the log entry itself).

   ⚠ **If you just recorded a mutation, this is already done.** The `--mutant` pass
   records the Verification Log entry its clean fence earned: it runs the exact normalized fence
   before applying the mutant, requires it to pass, and writes down what it observed. Running
   `adr-verify <task.md>` after `adr-verify <task.md> --mutant …` is the SAME fence on the SAME
   bytes a second time, which on a slow suite costs minutes per task.

   **Two cases still need their own run, and skipping them removes a check rather than a
   duplicate.** A task with **no mutation to record** — a `--human` sign-off, or a task whose
   mutant is already logged — runs `adr-verify <task.md>` on its own. And the **Red step keeps its
   own run always**: it is taken on a different tree, before the code exists, so no later
   invocation can have observed it. A fence run is its command AND the bytes it ran against.

   Iterate until it exits 0, counting runs per test name: red, green, final. A fourth run of one name stops and says why. For human-observed acceptance, record
   the sign-off with `adr-verify <task.md> --human "<who observed what>"`. Word the note as a
   verdict (`observed`, `approved`, `signed off`), because `adr-next` reads it:
   - A negator directly before an affirmative (`not approved`, `has not yet been approved`) is a
     STOP. So is a negative word in the note's own words (`withdrawn`, `failed`, `blocked`,
     `rejected`).
   - A negated negative (`not blocked`) and a counter with its count (`refused-unverifiable 0`) are
     not verdicts.
   - `NOT done: <follow-ups>` is a list of what is left, not a stop, but only after the note has
     affirmed what was observed.
   - A run report that affirms first and quotes a red run before a green one (`observed: red run 111:
     X failed; green run 222: ok`) is evidence, not a stop. So is `no tests failed`. An aside in
     parentheses after the green run is still read, so `(X fails on …)` there is a stop.
   - Four forms name a stop word without saying it, and are not verdicts (ADR-119 T3): a hyphenated
     code name ending in a stop word, after `no` and before its noun (`no canary-failed code was
     raised`); the phrase `stop word` (`restated without the stop word`); a quoted stop word, but
     only after a removal verb (`drops the word 'failed'`, and remove, strip, omit, `without the
     word 'blocked'`); and hook names in a list or before `hook` or `event` (`fires SessionStart
     and Stop`, `the Stop hook`). Their neighbours still stop: `no, canary-failed code`, `a
     canary-failed code`, `the stop word check failed`, `confirmed 'rejected'`, `the verdict is the
     word 'failed'`, `Stop the release`, `Stop failed`.
   - A note with neither an affirmative nor a negative word still counts as done.

   If the task `Covers:`
   spec facts, flip those facts' tags `@spec` → `@implemented` in the spec file. Only then may the
   README status flip to `done` — `adr-lint` rejects `done` without a matching exit-0 entry (for a
   human-observed Acceptance, a `· human-observed ·` sign-off), and (for acceptance recorded from
   2026-08-22, and only when non-test code changed) without a `mutant killed` entry in the Mutation Log.
5. **Review & Sign-off** (READY lane; a PoC skips it and ends "waits main"): Run `git diff` to review your own changes. Ensure no regressions or out-of-scope changes.
   Include the case that challenged the invariant from the [execution skill's Verify step](../execution/SKILL.md#verify).
6. **Commit**: Commit each small step as you go. After the one validating run and the review, make the final commit with message format `{adr-id}: {task-id} — {task-goal}`. Mark the Todo complete.

### Subagent escape hatches (Claude Code only)

Prefer inline execution. Use subagents only when they save more parent context than they cost:

- Task touches >5 files or requires reading large files: dispatch one `general-purpose` subagent to research + implement + validate, return a short summary.
- Final review on a large diff: dispatch a `general-purpose` subagent carrying the `review` skill's rubric on the diff instead of reviewing inline.
- Small tasks: stay inline.
- Each dispatched agent gets its own worktree and branch and is the sole writer of its files; the coordinator is the only landing writer.

### Subagent Discipline

When dispatching a subagent, the prompt must enforce:

- **Lead with the result.** The coordinator reads only the final message.
- **No restating the task.** The coordinator already has it.
- **Read budget.** Read only the task's `Affected Files` plus what they directly import. Cap at 10 files. If more is needed, return `blocked: needs <paths>`.
- **Search before read.** Use `Grep`/`Glob` to locate symbols. Do not read whole large files to find one definition.
- **Reference, don't quote.** Return `path:line` and short snippets only. Never paste full files.
- **Structured return** (only this shape):
  - `result`: `done` | `blocked` | `failed`
  - `files_changed`: list of paths
  - `acceptance`: command + exit code + last 10 lines of output
  - `notes`: only the deltas the coordinator cannot see in the diff
- **One stage per dispatch.** Do not chain research + implement + review in one subagent.
- **Return only what the coordinator acts on:** the structured fields above, not narrative.
- **No speculation.** If ambiguous, return `blocked` with the question.

## Audit the class, not the instance

A fix that lands is one member of a set, and the Verification Log proves only the
member. Run this sweep when a defect class occurs a second time (twice is a class); record it before that task is done:

1. **Name the class the fix belongs to** — the property that made this code
   wrong, stated so it can be searched for.
2. **Enumerate the siblings with a command**, not from memory. If the fix was
   "this regex crossed a newline", grep every regex in the file. If it was "this
   early exit skipped recovery", find every early exit.
3. **Put the sweep in the task's evidence**: the command, and what it returned.
   A sweep that found nothing is worth recording; a sweep nobody ran is not the
   same thing and must not read like one.

Siblings you leave for later are new tasks, named in the record. They are not
noticing-and-moving-on, which is how the same defect gets fixed four times as if
it were new.

## Ordering Rules

Behavior depends on task count:

- **≤5 tasks**: no wave logic needed; start tasks side by side, each on its own branch, ordering only a real Produces/Consumes edge.
- **>5 tasks**: group by wave from `tasks/README.md`. Tasks in the same wave run in parallel; a later task waits only for the tasks whose `Produces` it consumes, not for the whole wave.

**Contract coupling check (mandatory at any size)**: scan every task's `Produces` against siblings' `Consumes`. If task A produces a contract task B consumes, B codes against A's stated contract and starts at once; only the LANDING is ordered (A lands before B). A shared file is a rebase cost, not a reason to wait. `adr-lint` already enforces this ordering for machine-visible edges (T-id refs, backticked tokens) at the split gate; this execute-time scan is the safety net for prose-only contract references the lint cannot see.

## Failure Rules

- **Never LAND while a gate is red (a red work-in-progress commit on the task branch is fine), and make sure you would notice.** A gate whose result is
  printed but not branched on is decoration. The specific trap, hit twice in one session: running
  the gate inside a `for` loop and chaining the commit with `&&` — the loop's exit status is the
  last iteration's `echo`, so a printed FAIL sails straight into a commit. Gate the commit on a
  variable the loop sets, or run the gate as the command the `&&` actually tests.
- **Changing a gate invalidates the evidence taken under the old one.** After editing an acceptance
  command, `adr-lint` will refuse every task whose logged run or killed mutant proved the
  *previous* command.
  The tool-recorded full-fence digest catches changes below line one too. That refusal is correct.
  Re-run `adr-verify` on a clean tree and re-record; never edit the log.
  Note that `adr-verify` dirties the tree by writing its own entry, so verifying several tasks in
  one pass marks all but the first dirty — commit between runs if the sha matters.
- If validation fails, read the error, fix the code, and rerun. A test name runs at most 3 times per task (red, green, final); a 4th run stops and says why. Max 3 loops per task.
- If a task lacks files, proof, tests, invariants, risks, or stop condition, stop before editing and ask for a better plan.
- If a task remains blocked or ambiguous after 3 loops, stop, leave its Todo in progress, and ask the user for help.

## Pause / Continuation Gate

Before compaction, session end, or a blocked return, make the existing ADR chain sufficient for a
cold restart — do not create a parallel plan or handoff file:

- for split tasks, reconcile `tasks/README.md`, task status, and any affected Goal, Invariants, and
  Risks with the worktree and verification logs; for inline tasks, which have no tool-written log,
  reconcile the same fields with the worktree and the latest acceptance result;
- ensure every piece of context needed to continue is reachable from the ADR's existing `Spec:`,
  Cross-references, or task files;
- emit one restart pointer containing `/quality-harness:adr-execute <adr-path>`, the current task, and the blocker or
  next action.

## Close the loop — this skill has to grow

A pipeline whose process never changes is a pipeline that learns nothing. Before the completion
report, for each defect this execution hit that a rule could have prevented:

1. **Write it back to the team-memory MCP the host provides, if any** (say so when there is none),
   as a rule plus the mechanism that made it invisible — not a narrative of what happened. File it
   as cross-project only if the sentence would still be true in a repository sharing no code with
   this one.
2. **If it is a rule for THIS stage, append it to [references/lessons.md](references/lessons.md)**, dated, one or two
   sentences. That is what makes the skill mutate instead of the same defect being rediscovered by
   whoever executes next.
3. **If a gate could have caught it mechanically, change the gate** (`adr-lint`,
   `adr-verify`) rather than only writing prose. Prose is re-interpreted by every model version; an
   exit code is not. Before shipping a gate change, run it against the state it exists to reject and
   confirm it goes red, and against every existing corpus to confirm it does not cry wolf — a gate
   with false alarms is one people learn to skip, and then it protects nothing.

State explicitly in the completion report either what was added, or that nothing new was learned.
"Nothing new" is a legitimate and common answer; silence is not.

## Lessons

Append-only and dated, in [references/lessons.md](references/lessons.md) — each one earned a real
debug cycle. **Read it before writing an acceptance fence or judging whether a task is done.** It is
where the gate-that-cannot-fail cases live: a filter that matches nothing exiting 0, a mutant nobody
killed, a `done` row with no exit-0 entry behind it.

It is a supporting file so that this skill's instructions are not buried under accumulated history.

## Completion Report

Read and apply [completion proof](../work/references/completion-proof.md) for substantive completion reports and explicit status requests.

When all tasks are done:

1. Do not run a second suite for completion. If the ADR has a spec, `spec-verify --implemented <spec>` is part of
   the one task-end run: paste that run.
2. Provide a short summary: tasks completed, commits created, the spec-verify run, and any manual
   sign-offs or remaining user actions required before merge.
