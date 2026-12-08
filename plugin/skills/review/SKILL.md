---
name: review
description: Default code review skill, reading a diff and judging it. Use when the user asks for a review, PR review, audit of changes, a second opinion on implementation quality, or a test-quality review of tests as written. Loads a performance or security mode from references/ when the review centers on those. Do not use for implementation work, and do not use to measure what a suite actually detects — breaking a mechanism to see whether anything notices is `mutation-audit`.
---

# Review

Code review with an execution gate: no verdict on read-only evidence.

## Route by Risk

The coordinator routes review by lane first, then by `quality-harness:quality-policy`'s risk table:
FIX/PoC runs no review panel, READY gets one fresh review, HOTFIX gets a same-day review row. A delegated
reviewer does not re-route, and does not pull that policy into its own context.

Parallel reviewers are justified only for genuinely independent concerns. Do not create a panel
for routine work.

A delegated reviewer is a read-only leaf role: the plugin's `SubagentStart` hook gives it the leaf
contract, and it applies the blocking criteria below.

## Execution Gate (before any verdict)

A verdict issued from reading alone is prose interpretation, so it rests on executed evidence:

- Take the coordinator's observed command, exit code and output as the evidence. A reviewer runs a test
  only when it has no evidence, and then the one named test. The test budget lives in `quality-policy`.
- Run a task's `## Acceptance` command in the READY lane only; the PoC and HOTFIX lanes skip it.
- Run lint/type checks only when they are part of the repo's normal safety net and not already in
  the evidence.
- If nothing is runnable (docs-only, no test infra), state that explicitly — the verdict is then
  marked evidence-limited.

The coordinator supplies its observed command, exit code, and useful output as immutable evidence.
The reviewer may run additional checks but may not reinterpret a nonzero result as clean.

## Specialist Modes

- Performance-centered review → read `references/performance-mode.md` first.
- Security-centered review → prefer the built-in `security-review` skill for branch changes; for a
  scoped security pass inside a general review, read `references/security-mode.md`.

## Blocking findings

<!-- blocking-criteria -->
A finding blocks only when all are true:

1. It is inside stated scope or a regression caused by the diff.
2. It is material to correctness, security, data integrity, required behavior, or concrete
   maintainability.
3. It cites exact code plus a failing check, reproduction, violated contract, or direct trace.
4. It has a minimal in-scope remedy.
5. It explains why existing passing evidence does not already settle the concern.

Style preferences, future-proofing, alternative architectures, speculative edge cases, raw
duplication, and optional cleanup are advisory.
<!-- /blocking-criteria -->

## 3-Pass Protocol

Findings first, no long summary. Prioritize correctness → safety → integration → UX/operability.
No style nits unless they cause confusion or risk. Cite concrete evidence from the changed code and
its callers. Finish the independent checks across all three passes and return one batch of findings.
If a finding invalidates a later check, name the dependency and defer that check. Stop early only
when every remaining check depends on the fix. Prefer minimal fixes.

Every finding carries a severity, `blocking` or `advisory`, decided by `## Blocking findings` above.
Never manufacture new scope or auto-apply an advisory suggestion.

### Pass 1: Correctness and Safety

What can break immediately, corrupt data, violate auth, or produce wrong behavior?
Read the full diff, the touched functions, and their direct callers. Check invariants, branch
logic, state mutation, auth checks, error paths, rollback. Look for: wrong condition or missing
branch, invalid input/state assumptions, partial writes, auth bypass, race conditions, silent
failure, false success reporting.
Output blocking findings only (`## Blocking findings` above), each with Where / Symptom / Why chain /
Smallest fix. Use the 5 Whys below when the finding changes a record or gate.
What does success promise the caller? Check that promise against the agreed scope and trace a
supported case the author's evidence leaves open. Where possible, exercise it through the caller's
entry point and compare the reported result with the work actually done.
If the outcome depends on input, timing, or partial state, compare the ordinary case with one
where that condition changes. If two conditions can interact, or scale affects the result,
check the smallest example that exposes it. Replay it through the project's entry point or
identify the missing observation in the review.

### Pass 2: Integration and Wiring

Is the change wired into the system with one source of truth and no split paths?
Trace producers, consumers, side effects. Check event flow, state ownership, config authority,
runtime apply paths, lifecycle boundaries. Look for: duplicate mutation paths, unwired handlers,
stale caches, mismatched request/reply behavior, changed contract not reflected downstream, runtime
"hot apply" claims without real application, orphan tools/events/traits.

**Complexity is a question to ask here, never a number to enforce.** When a function's branching
makes you re-read it to answer "what selects this?", say so as a finding about the specific
confusion — which branch you could not follow, and what a caller would get wrong. Do NOT compute or
cite a complexity score: measured 2026-08-27, the metric counts branches per function and moves
under pure extraction, so it rewards splitting one hard function into three easy ones that are
harder to read together. ADR-003 forbids shipping it as a gate for that reason; this is the same
judgement delivered where it is actually actionable, at the diff, by a reader who can see what the
number cannot.

### Pass 3: Regression, UX, Operability

Even with correct logic, can users or operators get misled, lose work, or hit unclear failures?
Check user-visible flows, error messages, retries, reload behavior, pending state, observability,
unsupported actions still exposed. Look for: optimistic UI without acknowledgement, unsaved state
loss, misleading success messages, poor delete semantics, tests missing for the real failure mode,
logs that hide root cause.
### Adversarial pass: changes to anything that answers pass/fail

For a gate, a check, a test selector, a reader, or a cached verdict. Take the guarantees from the
requester's own words (the request, the record, the issue), not from the diff. Build and run
neighbour inputs that keep the answer green while a guarantee is broken: a deletion for an addition, a
rename, a partial or mixed change, another tree, a stale cache, an input that prints the success
words. Each green-while-broken input is a finding with the command that reproduces it. At most two
rounds (attack, fix, attack again); what remains goes to the backlog with its evidence.

## Test Review Standard

- No happy-path-only tests by default. Prefer tests that prove the real failure mode, regression
  path, invalid state, boundary condition, retry path, or partial-failure behavior.
- Test priority order: 1) reproduce the bug or failure mode, 2) the boundary that makes the bug
  credible, 3) the invariant that must never break, 4) happy path only if coverage would otherwise
  be misleading.
- If the bug came from wiring, state ownership, stale cache, async timing, or authorization, ask
  for a test that exercises that exact path.
- Flag flaky time-, order-, or network-dependent tests.
- Flag over-mocking that hides integration gaps, and tests that only mirror the implementation. Ask for
  the Real/Fake port passed in and the guard that counts direct outside calls, not only for fewer mocks.
- Reject test plans that never try to break new non-test behavior. A pure test refactor is exempt: it
  proves itself by the same tests passing.

## After a fix

After one fix round, the caller revalidates once using the touched packages and the evidence already collected.
Verify each reported blocker on the revised change and run the checks it previously prevented.
Trace the fix to the callers and behavior it could affect. Widen the review when a shared
assumption or contract changed. Close when the agreed behavior is verified and the blockers are
resolved. If a blocker persists or evidence is unavailable, report it to the coordinator.

## 5 Whys Root Cause

Only for a finding that will become a record or gate change: state the symptom → ask why until a design/assumption/structural
root cause (3–5 levels, don't force 5). Each "why" must cite code evidence. Validate the proposed
fix targets the root cause; if it only masks the symptom, say so and note the residual. Root cause
outside the diff → residual risk. Root cause reveals the change solves the wrong problem →
escalate before suggesting a fix. For every finding, verify the author's implicit assumption
against callers, data flow, and system contracts.

## Output Format

Summary: Approve / Approve with nits / Request changes: <primary reason>.
Evidence: commands run + exit codes (from the Execution Gate).
Findings, ranked: Severity - Where - Symptom - Why chain - Fix.
Optional: residual risks, missing tests (failure mode first).
When the harness requests ReportFindings: executed-evidence findings → CONFIRMED; read-only
inference → PLAUSIBLE.

## Model Discipline

- No invented defects; separate confirmed findings from hypotheses.
- Incomplete evidence → say what must be checked, don't guess.
- No vague findings ("seems off"), no padding to reach a quota; one well-supported finding beats
  several speculative ones.
- Claimed risk resting on an assumption → state the assumption.
- No implementation during review. Every finding specific enough that another agent can fix it
  without guessing. No regression claims without tracing the affected path.
