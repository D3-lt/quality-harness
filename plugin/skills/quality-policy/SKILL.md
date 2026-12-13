---
name: quality-policy
description: Apply universal scope, simplicity, verification, and risk-routing discipline to substantive code changes. Use when the main coordinator plans or completes an implementation; do not use as a second lifecycle router or preload its full body into child agents.
user-invocable: false
---

# Quality Policy

**Resolving `${CLAUDE_PLUGIN_ROOT}`.** If the placeholder is literal, use the path from `qh-root`.

Apply this policy in the main coordinating session. `/quality-harness:work` owns lifecycle classification; this
skill supplies the invariant and selects the least expensive quality depth that fits the risk.

## Quality kernel

- Preserve requested behavior and explicit non-goals; invent no features.
- Make the smallest coherent change and follow existing project patterns.
- DRY duplicated knowledge or policy, not merely similar-looking syntax.
- Use SOLID as boundary diagnostics, not as a demand for more types or layers.
- Add no speculative abstraction, configuration, fallback, compatibility path, or extension point.
- Require executed evidence before claiming success: the one run at task end, observed once, never re-run for its own sake.
- Before success the author tries to disprove the promise (`execution` "Verify"); a change to anything
  that answers pass/fail also gets `review`'s adversarial pass.
- Choose evidence by asking what could disprove the project's promise to its users. Start with
  the normal outcome. A **perturbation** changes one assumption the behavior depends on, such as
  delivery order or availability. If conditions can pass separately and fail together, or a size
  limit matters, try a bounded combined or extreme case (an **abomination**). State the expected
  outcome before the check. Carry the smallest revealing case into acceptance and review.
- Escalate material ambiguity or scope expansion to the coordinator or user.

## Route by risk, not size alone

| Tier | Signals | Quality path |
|---|---|---|
| PoC | A bug, a spike, or a new mechanism not yet shown to work | Lane `quality-harness:lane-poc`: red test, smallest change, one run, one break probe. No lint, review panel, mutant or gate. Ends "waits main", never "done". |
| HOTFIX | Production is broken now | Lane `quality-harness:lane-hotfix`: smallest reversible change behind a door, one probe at the door, review the same day, a follow-up ledger row. |
| Small | Local, reversible, no contract or trust-boundary effect | One writer; targeted check; inline scope/simplicity pass. |
| Moderate | Several coupled behaviors or meaningful regression surface | One writer; caller-observed checks; in the READY lane or on request, one fresh-context reviewer, spawned as `subagent_type: quality-harness:qh-correctness-reviewer`. |
| High | Auth, untrusted input, money/data integrity, concurrency, migration, public contract, production infrastructure, or cross-module ownership | Caller-observed checks; when Codex is installed (`command -v codex`), `node ${CLAUDE_PLUGIN_ROOT}/scripts/host-review.mjs --host codex --repo <repository root> --scope <uncommitted, commit SHA, or base REF> --requirements <text> --evidence <caller-observed JSON>`; when it is not, `/quality-harness:quality-cycle`. On Cursor, the same command with `--host cursor`. Pass the JSON as `externalReviews`. Do not ask a model to translate it. Fix only confirmed blockers. |
| Open decision | At least two credible designs remain and a wrong choice is costly to reverse | When a PoC is cheap, run the PoC first: it often settles the choice. Otherwise, when Codex is installed, `/quality-harness:codex-advise` first, then `/quality-harness:consensus` with `codex: false` only if two credible designs still remain; when it is not, `/quality-harness:consensus`. Otherwise decide directly. |

Large mechanical work does not automatically need a panel or ADR. Parallelize only independent
research or file ownership that can be isolated without coordination collisions.

Lane first, risk second. Preconditions, lint, review and the mutant bind the READY lane only; Small and
Moderate gate only READY work. The coordinator writes the lane on the first line of the task file; PoC is the
default for a bug or a new mechanism. The order of a new mechanism: record and task Draft, PoC, correct the
record to how it really works, lint, ready. No Accepted record for an idea not yet tried.

## Test budget

This is the one place every skill points to for how much testing a change gets.

- Red once: write the failing test first and see it fail once.
- While coding: no test runs. Commit after every small step on the task branch (WIP commits are fine).
- At task end, once: the touched packages, plus the repository-wide root rules, plus ONE mutant, and only
  when non-test code changed. A pure test refactor proves itself by the same tests passing and relocked.
- Count each test run against the [retry limits](#retry-limits).
- No `-count>1`, no `-cpu` lists, no rerun loops. An observed result is evidence once, never re-measured.
- The full suite, race and browser tests run once per release candidate, in the gate before merge: never per
  commit, never in an edit hook.

## Retry limits

Stop at the first applicable limit. A new stage or reviewer does not reset a task's budget.

- Run a named test at most three times per task (red, green, final). Before a fourth run,
  stop and explain which evidence is missing.
- After three attempts at the same failing stage, leave the task in progress and ask for help.
  Each attempt must address a new finding. Stop immediately for a missing decision or permission.
- For an adversarial review, allow two rounds. Probe the guarantee, fix the confirmed defect,
  then probe the repair. File any remaining findings with the reproduction.
  When a review workflow returns `revalidation-required`, revalidate the touched packages once
  and follow its `next` instruction. Count these checks against the same test budget.

## Class audit

Name the property that defines the set. Enumerate all members with a repeatable command,
such as a repository search or `adr-context`. Record the command, scope and count, including
an empty result. If the search was incomplete, name the gap. State which members you excluded
and why. For example, when a timeout misses one child, inspect every path that starts a child.

## Codex effort

For both advice and review, honour an explicit supported choice. Otherwise state and pass the
lowest level that fits the question. Skip these sessions for a PoC or HOTFIX.

| Effort | Scope |
|---|---|
| `high` | Local change, focused hypothesis or bounded tradeoff |
| `xhigh` | Cross-module contract, migration, concurrency, security or data integrity |
| `max` | Coupled decisions or subsystems that require deeper analysis in one session |
| `ultra` | Broad system review, incident strategy, irreversible decision or exhaustive analysis |

On a new or upgraded installation, confirm the model and effort with
`"<absolute-codex>" debug models --bundled`. If unavailable, report the limitation.
Never substitute another model or silently downgrade the effort.

## Shape of the code (ETL)

- Think in pipes: read a queue, transform (T), write a queue. A T is pure: one value in, one value out,
  no clock, no env, no file, no network, no store, no random.
- Everything outside (files, git, env, time, processes, network, stdin, random) is reached only through a
  wrapper: one interface with a Real and a Fake, passed in like a clock. Never call it directly.
- Two parts of unlike shape never call each other: put a translator between them, T1(T3(T2())). A new
  need is usually one more step between two unchanged parts.
- An exported function takes one input struct and returns one output struct (+ error). A new need adds a
  field; the zero value is the default; callers do not break. Small private helpers keep plain arguments.
- Nothing eats its own output: a step does not write into its own input or call itself to go again.
  Repetition is an outside loop that feeds the step.
- A unit test is a fixture through a T: input file -> T -> expected file. Fixtures are samples taken from
  the real source or pipeline, never invented. Milliseconds, offline, same answer every run and host.
- Every queue between two Ts can be written out as a file. "What does step X receive" is answered by
  piping a fixture through the Ts and reading the files, not by reading code.
- A bug found live: follow `quality-harness:debug` (red fixture case first, then the fix; the case stays).
- A drifting test (result or time changes with load, order or hour) is a bad test or bad code: it touches an outside service
  or the real clock. Wrap the outside (fake clock, fake service) and test the domain logic; never raise a timeout or retry.
- A test that needs sleep, a real port, real env or a real store is a missing wrapper. Add the wrapper,
  do not rerun until green.
- Guard: a check counts direct outside calls and exported functions with more than two parameters;
  the target is 0.

## Evidence contract

The coordinator executes the repository-owned acceptance command before asking for a verdict and
records:

```text
status: executed | unavailable
command: exact command, or empty when unavailable
exitCode: integer, or null when unavailable
summary: useful output or the concrete limitation
```

Use normal project commands. When a recorded run is useful, explicitly run the project's declared check through `qh-check`.
It is optional: hooks do not demand a check or refuse publishing because no check ran. A nonzero result cannot support a clean verdict.

## Blocking review findings

What makes a finding blocking is the `## Blocking findings` block of `quality-harness:review`: the
coordinator reads the criteria there and does not restate them. Never auto-apply reviewer
suggestions. Permit one fix and one re-review; repeated or disputed findings return to the
coordinator.

## Delegation boundary

Spawned agents are leaf roles unless explicitly assigned as coordinators. Give each child its role,
owned scope, non-goals, repository context, and expected evidence. Do not inject or invoke `/quality-harness:work`
inside a child; the plugin's `SubagentStart` hook supplies the compact leaf contract.

Each child gets its own worktree and branch and is the sole writer of its files. The coordinator is the only
writer of what joins the parts (indexes, the integration) and the only landing writer.
