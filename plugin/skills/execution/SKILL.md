---
name: execution
description: Implement a decided code change with the smallest coherent diff and fresh executed evidence. Use when the request authorizes implementing a bug fix, a bounded feature, or a small refactor. If a durable design decision is discovered, return it to the main coordinator rather than silently expanding scope. Do not use for review-only work.
---

# Execution

Implement the assigned outcome; do not become a second lifecycle coordinator. When spawned, you
are a leaf role: the plugin's `SubagentStart` hook gives you its contract.

## Before editing

1. Restate the requested behavior, owned scope, and non-goals.
2. Write the promise before code: what a caller may believe when this change reports success, and
   what is DEFERRED (true only later, or not at all). The report is checked against both.
3. Read repository instructions, touched entry points, callers, invariants, side effects, and tests.
4. Step 1 of the task is a red test seen to fail once (budget: `quality-policy`); for a bug follow
   `quality-harness:debug`.
5. If the task requires an unresolved product choice, public contract, persistent-state shape,
   trust boundary, or costly ownership decision, stop and return it to the main coordinator.

File count alone does not require an ADR. An existing accepted plan or ADR remains authoritative.

## Implement

- Make the smallest root-cause change that satisfies the assigned behavior.
- Follow existing project patterns and preserve unrelated user changes.
- Do not add speculative features, configuration, fallbacks, compatibility paths, dependencies,
  interfaces, or extension points.
- Apply DRY to duplicated knowledge or policy, not merely similar syntax.
- Use SOLID as a diagnostic. Add an interface only for demonstrated substitution or multiple real
  consumers, not hypothetical flexibility.
- Do not bundle adjacent cleanup or refactoring.
- Shape the change as a pure T plus wrapped outside calls, tested by a fixture file. The rule is in
  quality-policy "Shape of the code (ETL)"; do not restate it.


## Read and edit in batches

- Plan the reads as one read of every site you will touch, many ranges in one call, before the first edit.
- Count before reading: find how many places match, then read those sites, not whole files.
- Plan the edits as one batch, and make the same change at many sites as one substitution, not N edits.
- Check that every edit landed. An edit that matched nothing is a failure, never a quiet success; so is
  one that matched more places than you meant.
- A refusal names what to fix: read it and fix the cause; never force past it.
- When `mrw` is on PATH, use it for all of this: `mrw read` for the reads, one `mrw write` plan for the edits.
## Verify

- Run the smallest project-owned command after the final edit.
- Expand verification only when a material boundary requires it.
- Report the exact command, exit code, and useful output.
- If no relevant command can run, report `EVIDENCE-LIMITED:` with the concrete reason.
- Never turn a verification limitation into a clean verdict.
- Before calling it done, try to disprove the promise: pick a neighbour case the change treats
  differently from the reported example (a deletion for an addition, a rename source, a mixed change,
  another tree, a stale cache) and run it through the real entry point, not a helper. It joins the
  task-end run. For a retry, interrupt a batch after its first write, retry it, and count the writes
  per item. Shrink a failure that requires several conditions to its smallest replayable example.
- Test budget (quality-policy "Test budget"): no test runs while coding except the one red run; commit after
  every small step; at the end run the touched packages and the root rules once, plus one mutant only when
  non-test code changed; a test name runs at most 3 times, a 4th stops and says why; no `-count>1`, no rerun
  loops. The full suite belongs to the gate.

## Return

Read and apply [completion proof](../work/references/completion-proof.md) for substantive completion reports and explicit status requests.

- Changed files and why each was necessary.
- Exact checks and their results. For a fix, answer “Which case could have passed while the
  behavior was wrong, and what did the entry point actually do?” Include the command and observed
  result, or say what prevented the check.
- Confirmed remaining risk or evidence limitations.
- The answer to: what did I run that could have made this look green while it was wrong?
- Commit work in progress on the task branch after every small step. Do not push, deploy, merge, or migrate unless the caller explicitly authorized it.
