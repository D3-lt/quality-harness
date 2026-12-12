---
name: mutation-audit
description: Break a mechanism on purpose and check whether anything notices, to find tests and contracts that assert nothing. Use when the user asks whether the tests actually test anything, wants mutation testing, suspects a suite is green for the wrong reason, asks "are these tests real", or at the end of a READY-lane task whose non-test code changed (one mutant, once). Do not use to judge a diff or to review code someone wrote — that is `review`; this skill never reads for quality, it only measures what a suite detects.
---

# Mutation Audit

**Resolving `${CLAUDE_PLUGIN_ROOT}`.** Paths below use it. If it reaches you as
literal text rather than a directory, this skill was loaded under its bare name
from a personal skills directory — which is not a plugin, so the placeholder is
never substituted there. Run `qh-root` and use what it prints in place of it.

A passing suite is a claim, and it is the one claim nobody checks. A test that stays
green with its mechanism broken is asserting something else — usually that the code
imports, or that a fixture still parses.

This skill measures detection: break something, see whether the suite says so. It
does not read code for quality and it does not judge a diff. `review` does that, on
the code as written; this works on the code as broken.

## When to use

- "Do my tests actually test anything", "are these tests real", "mutation testing".
- A suite went green through a change that should have broken it.
- At the end of a READY-lane task, one mutant, once, only when non-test code changed. On an explicit
  request, before trusting a passing run on something that matters — a release, a gate, a parser, a
  platform path you cannot execute.
- After adding a contract that lives in a string: a tool name in a document, a
  documented flag, a routing description.

Not for reviewing a diff, not for finding bugs by reading, and not for raising
coverage — coverage says a line ran, which is a different and weaker claim.

The FIX/PoC and HOTFIX lanes never run this skill. A pure test refactor needs no mutant: the same tests
passing, relocked, is its proof. The test budget lives in `quality-policy`; do not restate it here.

## The cheap half needs no mutation

Most mutation testing is expensive because it rewrites source and re-runs a suite
per mutation. The highest-value finding needs neither.

**A contract string that appears in no test is already unasserted.** You can read
that off the tree. Tool names inside documents, `templates/...` paths, documented
`--flags`, and the clauses of a skill description are all contracts, and no
compiler touches them — so nothing notices when they rot, and the suite stays
green while saying so confidently.

Start here:

```
"${CLAUDE_PLUGIN_ROOT}/bin/qh" mutate-propose [repo-root]
"${CLAUDE_PLUGIN_ROOT}/bin/qh" mutate-propose --json    # candidate catalogue entries
"${CLAUDE_PLUGIN_ROOT}/bin/qh" mutate-propose --all     # including covered strings
```

It reads, writes nothing, takes no lock, and always exits 0. Three states, and the
middle one is the interesting one:

| state | meaning |
|---|---|
| `ASSERTED` | a test file names this string |
| `CATALOGUED` | only the mutation catalogue names it — a mutation exists, nothing asserts it |
| `UNASSERTED` | neither |

`CATALOGUED` without `ASSERTED` is how a promise survives its own deletion. Measured
here on 2026-08-26: `adr-execute`'s `tick off a task` trigger sat in that state, a
mutation deleting it left every test green, and an eval had shown the day before
that the wording carried a case from 0.00 to 1.00.

Triage the output. Most clauses are prose and deserve no test; saying so is also an
answer. Assert the ones where deleting the string would change what the software
does, and move on.

## What is worth a catalogue entry

A mutation earns its place when a real edit could plausibly produce it and the
result would be wrong. `s/true/false/` across a file generates noise;
`s/adr-verify/adr-check/` in a document is a Tuesday.

The classes worth hand-writing, because no language mutation tool reaches them:

- **Wrong tool or command name** — a document promising a binary that is not shipped.
- **Wrong or moved path** — a template, fixture, or script reference that no longer resolves.
- **Wrong, missing, or incomplete parameters** — a flag documented but never declared, a
  required argument the caller stopped passing, a call that still type-checks with one
  argument dropped.
- **Wrong order** — two guards swapped. This is the one that hides: both orders usually
  pass the happy path and differ only on the case the guard exists for.
- **Wrong placement** — a check moved outside the loop, a release moved before the read,
  a repair that runs before the lock that was supposed to protect it.
- **Unscoped change** — a filter, `LIMIT`, or path predicate deleted so the operation
  quietly applies to everything.
- **Platform and shell shapes** — an exit code, an error string, or a path separator for
  a system you are not running on.
- **Permission and environment failure** — the branch taken when a file is unreadable, a
  binary is missing, or a command cannot start at all.
- **A control that refuses nobody** — an authorization check, a healthcheck, an engine
  binding, a mass-assignment guard: something that exists, is documented, and gates
  nothing. Mutate the CONTROL, not the code it guards.
- **A success signal not gated on success** — a piped exit code, an unconditional `echo`,
  an `&&` whose left side short-circuited before the thing ever launched.
- **An outside call not behind a Real/Fake port** — a direct clock, env, file, network or process call
  in code that should take a port. Mutate the call and see whether any test notices; the control is a
  guard that counts direct outside calls, target 0.

For ordinary code — flipped comparisons, off-by-one, negated conditions — use the
language's own mutation tool (`cargo-mutants`, `mutmut`, Stryker, PIT; Infection for PHP,
`gremlins` or `go-mutesting` for Go, `muter` for Swift). It does that
better than a hand-written list, and leaves you free to spend the list on the above.

## When the fault depends on earlier actions

Choose one public operation sequence and write down what the user should observe at the end.
For a queue, enqueue A and B, cancel A, then drain. Only B should arrive. Ordinary enqueue and
drain can stay green while cancellation is broken.

In a scratch checkout, run the sequence test once on working code (green) and once with only
cancellation disabled (red). Record which named assertion fails and its expected and actual
values. This separates what the extra test detects from what the ordinary suite already covered.
If loading or setup fails before the assertion, record the sequence as unverified. Keep the
smallest reproducing sequence with the regression test.

For a public operation that promises to leave a particular observation unchanged, run an
untouched subject, a fresh subject with the operation, and a second untouched subject.
Try the smallest **supported** configuration as well as an ordinary one. For example, after
peeking at an iterator, compare the items left to drain with cache capacities zero and two.
After looking up a missing bucket, compare the visible keys as well as the contents of
existing buckets. Pick the expected relation from the public contract before inspecting a fix.

In Go, the following probe uses three independent subjects and a detached, comparable
snapshot. Keep the observations with the verdict. If setup, observation or readout
fails, propagate that failure and leave the comparison unverified.

```go
func compareObserver[T any, S comparable](fresh func() T, observe func(T), snapshot func(T) S) (verdict string, before, observed, repeated S) {
    before = snapshot(fresh())
    subject := fresh()
    observe(subject)
    observed = snapshot(subject)
    repeated = snapshot(fresh())
    switch {
    case before != repeated:
        verdict = "unstable"
    case before != observed:
        verdict = "changed"
    default:
        verdict = "preserved"
    }
    return
}
```

Replay once per revision, and only when a finding needs attribution to a change. A failure on both is
a separate finding. Keep the named assertion, observations and revision pair with the result.

## Choosing what to gate at all

This skill measures what a suite detects. The question upstream of it — what
deserves a gate — has one answer, and this plugin's design records it:

> **Don't ask for simple code, ask for code whose mechanism a deleted line
> breaks.**

A gate earns its place when it asserts an observable property that no
restructuring satisfies. Four that qualify:

- *"This test must fail when I delete the wiring"* — a killed mutant.
- *"A doc comment must document the declaration it sits on"* — a doclint.
- *"Every catalogue tool appears in the README"* — a count that cannot drift.
- *"Every mint path honours the exemption"* — written against the paths, not
  against a function.

None can be satisfied by moving code around.

**A complexity threshold is the counterexample, and it is worth naming because it
is the one people reach for.** Cyclomatic complexity counts branches per
function, so splitting one twenty-branch function into five four-branch ones
turns the metric green with the total branching unchanged. Measured 2026-08-27
with a five-run A/B on the same task: the instruction "this repository fails CI
on any function whose cyclomatic complexity exceeds 8" was inert in four runs of
five, and the single run that obeyed it split the code AND pushed total branching
over budget — the only run that changed shape was the only run that got worse.
The unprompted baseline wrote the simple version 5/5.

As a **conversation trigger** the same number earns its place: "this function
crossed 15, come look" is information, and nobody is being refused. As a gate it
buys a compliant number and teaches that splitting is the goal.

## The control is the thing to break, not the code it guards

The two classes above are worth their own section because the instinct is
backwards. Asked whether an admin panel is safe, the reflex is to mutate the
panel. The finding is in the CHECK: delete the authorization middleware from the
route and see whether anything at all goes red.

Four from one audit, 2026-08-27, all in code that had tests and passed them:

| the control | what it claimed | what it gated |
|---|---|---|
| admin panel authorization | a docblock beside it said restricted | nobody — it served its rows to anyone |
| the test suite | four documents said PostgreSQL | SQLite; it never touched the engine it named |
| the container healthcheck | reported healthy | not the pages, every one of which returned 500 |
| `may_write` outside the fillable list | mass assignment blocked | it was the one that WORKED — putting it back turns a test red |

Only the fourth was real, and it is the shape the other three should have had:
break it and something goes red. For each of the others the mutation is obvious
once the control is the target — remove the middleware, point the connection at
the documented engine, make the health endpoint's dependency fail — and each
takes minutes.

**A success signal is a control too.** Three ways one lies, all seen in one
session: an exit code swallowed by a pipe, an `echo` that runs whatever happened
above it, and an `&&` whose left side short-circuited so the thing it was
chaining never launched. The mutation is the same in all three — make the
underlying operation fail, and check the signal changes. If it does not, the
signal was never about the operation.

The tell that you are in this class: the check and the thing checked can be
described separately, and the check would still print the same thing if the
thing were deleted.

## A platform you cannot run is still testable

You will not execute PowerShell on macOS, and a mutation catalogue that pretends
otherwise is decoration. The pattern that works: put the platform's vocabulary in a
**classifier** with its own table of strings and exit codes, test the classifier
directly on that vocabulary, and mutate the table.

The plugin's validation classifier in `core/hooks` is a worked example. `cmd.exe`, PowerShell,
Win32 and Docker Desktop failure text and exits 126/127/9009 map to a verdict, and
deleting an entry from the table fails a test on any host. The audit is of the
mapping, which is where the bug was: before the taxonomy, 8 of 9 Windows shapes were
misread and 6 of them as `passed` — a check that never ran, reported as a clean pass.

## What a mutant costs, and how you choose its tests

A campaign is a separate opt-in run, never the default step of a task. It costs `mutants × (setup + test time)`. Per entry, only `setup` is yours
to choose, and it is where catalogues go wrong: given no rule, an entry names
whatever suite already has a known command, and a suite that builds a database
builds it once per mutant.

**The rule: a mutant's `tests` is the narrowest set that can observe the mutated
line.** Narrow means fewest processes started and least state created. It is not a
test tier — a unit test with a database fixture is expensive, an end-to-end test
with none is cheap. Choose by what a test builds, never by what it is called.

**How to say it.** The narrowing is a test-name filter your runner already has, and
the entry carries it beside `tests` — `only` in this catalogue's schema:

| runner | flag |
|---|---|
| `node --test` | `--test-name-pattern <regex>` |
| pytest | `-k <expr>` |
| `go test` | `-run <regex>` |
| `cargo test` | a positional `<substring>` — nextest takes one too, or `-E <filterset>` |

Take the value from the runner's own report of WHAT KILLED the mutant, never from a
guess: a campaign prints the failing test's name, so one full campaign hands you every
value. ⚠ It does not WRITE them — a killer's name is not yet a filter. Half of these
runners take a regex and half take a substring, so a name carrying `(`, `.` or `[`
matches something else, or nothing, until you escape it. Translate it yourself, put it
in the entry. The narrowed run proves itself inside the one mutant run: it must kill the mutant, and its baseline must run the tests it names.

⚠ **A filter that matches NOTHING is the trap, and it fails differently per runner.**
`node --test` exits **0** and reports the FILE as one passing test, so a mutant under
it reads GREEN — "the tests did not notice", said of tests that never ran. pytest
exits **5** (no tests collected), so a runner checking only `!= 0` calls it a kill.
Opposite symptoms, one rule: a filter that selected nothing measured nothing, so its
mutant is neither GREEN nor RED. A runner that knows how many tests a narrowed entry
names should report a baseline that ran fewer of them, none included, as STALE, which
fails the campaign; a baseline that could not be shown to run anything is UNPROVEN
(ADR-005). Check what your runner
reports RAN, not just what it exited with — and use the same filter for the mutant and
its baseline, or the baseline licenses a different measurement than the one taken.
A test that runs and asserts nothing is the other half, and no filter check sees it: the
linters `expect-expect` (eslint-plugin-jest, eslint-plugin-vitest) and `testifylint` (Go)
catch it without running anything.

Five rules, in the order they save the most:

1. **A mutant never owns setup.** A database, container or server is built once for
   the campaign. A test that needs clean state takes it from a snapshot or from a
   transaction it rolls back, never from a rebuild. Per-mutant setup multiplies by
   the mutant count, so nothing else here matters until this holds.
2. **Never catalogue a mutant on a line no test executes.** Take coverage from the gate run, not from
   an extra run; it shows which lines those are and removes every mutant that could only ever report
   `GREEN`.
3. **A mutant whose only killer needs fresh expensive state on every run is a
   finding about the code, not a cost to pay.** Rule 1 cannot share that state, so
   the behaviour has no cheap observation point. Record that; do not buy it.
4. **Restrict the operators you delegate.** When you hand ordinary code to a
   language mutation tool, cut its operator set rather than running the default.
   Offutt et al. (1996) found five of twenty-two operators reproduced the full
   set's mutation score within half a percent at roughly a quarter of the mutants.
   The hand-written classes above are already a restricted set, for the same reason.
5. **Reuse verdicts.** A verdict is a function of `(file, from, to, tests)`. A runner
   that caches on that key re-runs only entries whose inputs changed; use that mode
   when the tool has one, and treat a run without it as a full campaign.

**One trade-off, stated here because it is otherwise found late.** Narrowing test
sets raises the number of DISTINCT sets, and a runner takes one unmutated baseline
per distinct set — so narrowing trades per-mutant time for baseline spawns. Measure
your own crossover: count the mutants, count the distinct `tests` sets, and
`sets / mutants` is what the baselines cost in spawns. On this plugin's own
catalogue on 2026-09-06 that ratio was under a tenth, which is why narrowing wins
here. Stop narrowing when the baselines cost more than the narrowing saves.

Run the cheap half first. A `CATALOGUED`-without-`ASSERTED` finding costs one read;
the campaign that would find it costs everything above.

## Running the mutations

The catalogue is JSON. Each entry names the file, the exact string to replace, its
replacement, and the tests that should notice:

```json
{ "label": "Recognize ignored directories with uppercase letters",
  "file": "core/hooks/orientation.go",
  "tests": ["tests/shell-hook-parity.test.mjs"],
  "from": "\t\tif uninterestingDir.MatchString(asciiLower(part)) {",
  "to":   "\t\tif uninterestingDir.MatchString(part) {" }
```

`from` must match **exactly once** in the file, or the entry no longer describes the
code and asserts nothing.

Five verdicts, and three of them are not the pair people expect:

- **RED** — the tests noticed. This is success.
- **GREEN** — the tests did not. The mechanism is broken and the suite is content.
- **HUNG** — noticed, but by never terminating. Real: removing an upward-walk guard
  makes the loop run forever because a filesystem root is its own parent. A hang is
  not a pass and not an ordinary failure.
- **STALE** — the string matched zero or many times, or a narrowed entry's baseline ran
  fewer tests than it names. The entry has rotted and is measuring nothing, which looks
  identical to passing until you check.
- **UNPROVEN** — the unmutated baseline did not pass, or could not be shown to run
  anything, so whatever the mutant did proves nothing either way.

When a mutation comes back GREEN, **fix the test, not the code**. The code was
correct before you broke it. What is missing is the assertion, and writing one that
fails against the mutation and passes against the original is the whole deliverable.

## Safety — this rewrites real source

A runner mutates files in place and restores them from a journal. Three things must
hold, and each one is here because it failed:

- **One runner at a time per worktree**, via a pid lock scoped to the worktree path. Two concurrent runs
  in one tree restore each other's files and both report nonsense; runners in separate worktrees never wait.
- **Claim the lock before repairing the journal.** A second invocation that recovers
  first will un-mutate a live campaign's file and delete its journal; the first run
  then measures unmutated source and calls the mutation unnoticed.
- **Refuse a dirty working tree** for the files the run will touch. An edit made while
  a campaign is in flight is silently rolled back by the restore — the work looks
  applied, the tests run against old code, and the only symptom is a failure that
  makes no sense. This happened three times in one afternoon.

The journal is written to disk **before** the source is touched, because `SIGKILL`
runs no JavaScript and an in-process exit handler will not save you. Recover leftovers
at startup.

## Reporting

Give the count and the survivors, not a percentage alone. `134/135 noticed` with the
one survivor named is actionable; `99.3%` is not.

For each survivor: the mutation, the suite that stayed green, and what the missing
assertion has to check. Say plainly when a survivor is not worth an assertion — a
catalogue kept honest by pruning is worth more than one kept large.
