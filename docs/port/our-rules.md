# Rules this change follows — the yardstick for a better, faster Quality Harness

Up: `docs/port/README.md`. What a team that runs N coding agents at once found works, in practice, beside the
current Quality Harness. Every reader of the harness (skills, hooks, gates) is checked against this file.
Each rule has its why. Nothing here is specific to one project.

## 1. Think in pipes (ETL)
- Everything is a pipeline: read a queue -> T (transform) -> write a queue. A T is pure: one value in, one out,
  no outside call, no clock, no store. Why: a pure T is tested in milliseconds, reused anywhere, scaled by copies.
- Outside things (files, git, env, time, processes, network, stdin, random) are devices at the ends, reached
  only through a port. Why: they are what makes code slow, flaky and hard to test.
- Two parts of unlike shape never call each other: a translator sits between, T1(T3(T2())). A new need is
  usually one more step C between A and B, with A and B unchanged. Why: no part learns another's shape.
- A T is not bound to its place: the same T runs at any position, at write time (precomputed) or read time.
  Reorder by cost: a T that drops records runs before an expensive one. Why: placement is a plan, not a copy.
- Intermediate mode: every queue between two Ts can be written out as a file; "what does step X receive" is
  answered by piping a fixture through the Ts offline and reading the files, never by reading code and guessing.
- Nothing eats its own output: a step never writes back into its own input or calls itself to go again;
  repetition is an outside loop. Why: a self-feeding step hides its own termination and its retries.

## 2. Wrap everything outside
- Every outside call goes through one interface with a Real and a Fake, passed in (like a clock). A guard counts
  direct calls down to zero. Why: a test that needs sleep, a real port, real env or real data is a missing wrapper.
- Time is an argument: code takes a clock; a loop is a pure tick(now) in a thin shell; the Fake's Advance fires
  due timers synchronously. Trap: an OS wait bound (socket deadline, dial, pipe) stays wall time.
- Boundaries speak in types: an exported function takes one input struct and returns one output struct (+ error);
  a new need adds a field, the zero value is the default. Why: no caller breaks when the input grows.

## 3. Tests: fast, offline, from real samples
- A unit test is a fixture through a T: input file -> T -> expected file. Milliseconds, deterministic, no network,
  no real clock, no real store. Fixtures are samples taken from the source or the real pipeline, never invented.
- A bug found live first becomes a red fixture case; then the fix; the case stays.
- Real services answer only how the RUNNING system behaves (time, load, the door), as the last probe.
- A test that waits real time is e2e, not unit. A flake is a real thing (clock, process, shared state) inside
  a T: find it and fake it; never rerun until green.
- A drifting test (its result or its time changes with the host's load, the run order or the hour) is a bad test or bad code,
  never bad luck: it reaches an outside service or the real clock instead of testing domain logic, so it is an e2e test dressed
  as a unit test. The fix is a wrapper (a fake clock and the like), not a longer timeout, a retry or a quieter host.
- A test gives the same answer on every run, host, order and load.

## 4. The test budget (TDD without overtesting)
- Red once: write the failing test first and see it fail, once.
- While coding: NO test runs. Commit after every small step (work-in-progress commits are fine).
- At the end of the task: the touched packages, plus the repository-wide root rules (guards), plus ONE mutant
  when non-test code changed, once. A pure test refactor proves itself by the same tests passing (and relocked),
  not by mutants.
- A test name runs at most 3 times per task (red, green, final). A 4th run means stop and say why.
- No -count>1, no -cpu lists, no rerun loops, no burners; an observed result is evidence once, never re-measured.
- The full suite, race and browser tests run ONCE per release candidate, in the gate before merge — never after
  every commit, never in an edit hook.

## 5. Lanes: how much ceremony a change gets
- FIX / PoC lane: a red test, the smallest change, a proof it works and how it fails. No ADR lint, no matrix,
  no review panel, no mutant, no gate. Ends "waits main" — never "done".
- READY lane: after the PoC is accepted: the decision record and task are corrected to what really works,
  then lint, review, the mutant, done, and the change goes to the gate.
- HOTFIX lane (production is broken now): the smallest reversible change behind a door (blue/green, a switch
  back in one step), one probe at the door, then the record and the tests follow the same day. Why: a gate that
  blocks a production fix behind a full suite turns a minutes-long outage into hours.
- Order of a new mechanism: decision record + task DRAFT -> PoC -> if it works / how it fails -> correct the
  record to how it really works -> lint -> ready. No accepted record for an idea not yet tried.

## 5b. One writer per domain (CQRS), in new code and in refactoring
- Each domain (a package or module) owns its state with ONE writer; everything else reads a read model (an immutable value or
  a snapshot) or sends the owner a command. Why: two writers need a lock and an order; one writer needs neither and scales by
  readers. Applied when code is written or refactored, not as an audit of old code.

## 6. N agents at once
- One agent = one worktree = one branch = one writer of its files. Whatever joins the parts (the integration,
  a shared index, the release) has one writer of its own.
- Split work at a real boundary (a package, a module, a file, a record) so parts share no state; agents work
  side by side, never "after X lands": a shared file is a rebase cost, not a reason to wait.
- Each agent proves only its own change (touched packages + its mutant). A landing loop stacks every finished
  branch onto the release and runs the gate ONCE on the stacked tip, spread over several hosts.
- A gate is spread: race shards, packages and lint jobs split over hosts and cores; no host idles while one runs.
- Every wait is bounded (timeout); every long step runs in the background; agents are woken by events, never
  by polling.

## 7. Speed of the gates themselves
- A gate is code like any other: pure checks over an in-memory model of the corpus, I/O at the ends (read the
  files once, run git once), records checked in parallel. Why: a lint that rereads the same file thousands of
  times or runs on one core is the slowest step of every agent.
- A gate's answer is reproducible: same input files -> same output bytes; golden files prove a port or a
  speed-up changed nothing.

## 8. The class, never the instance
- A bug, a request or a review finding is a member of a class: name the property, enumerate the members with
  a command, fix it once in one shared place, report the count. Twice is a class.
- A repeated mistake moves into the action that would have refused it (a gate, a hook, a check), tested both
  ways; a rule repeated only in text becomes noise.

## 9. Reversible fast, irreversible stops
- Reversible (a branch, a door, a generation, a backup) goes without asking per step. A delete, a production
  write outside an agreed plan, or anything a user will feel waits for a human's word.

## 10. Go style (new code and refactoring)
- A lock lives in a closure with defer unlock (every return and panic unlocks); better a generic guard: Locked[T].Do(func(*T)),
  Shared[T].Read/Write/Update(func), View[T,R]. No I/O, send or callback under a lock. Why: a bare Unlock before a return is the
  classic leak, and a guard makes the critical section visible and countable (an arch test can ratchet bare Unlock to 0).
- One writer per domain (section 5b); no package-level mutable state; anonymous functions for the critical section, the command
  to an owner and scoped cleanup. select and map order are random: priority is an explicit check, ordered keys are sorted.
