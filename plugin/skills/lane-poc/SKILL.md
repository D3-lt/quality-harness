---
name: lane-poc
description: Run the PoC lane for a bug, spike or unproven mechanism. Use when it must be shown to work before any record or gate.
---

# Lane: FIX / PoC

Find out that it works and how it fails, cheaply, before any ceremony. The test budget and the code shape
are in `quality-policy` ("Test budget", "Shape of the code (ETL)"); this skill points to them.

## When it applies

A bug, a spike, a new mechanism not yet shown to work, or any change the user wants proven first. The
coordinator writes the lane on the first line of the task file; PoC is the default for a bug or a new mechanism.

## What it runs, in order

1. Draft record: Status `Draft`, the idea in words, one proof line ("what shows it works") and one failure
   line ("how it may fail"). One task file at most. No Proof map, no Mutation Log, no alternatives list.
2. Red test, seen to fail once (a bug: follow `quality-harness:debug`; budget: `quality-policy`).
3. The smallest change. Commit after every small step on the task branch; work in progress is fine.
4. Proof: one run of the touched package, green. Then one probe of how it fails (the break case).
5. Correct the draft record to what really happened: what worked, what failed.

## What it skips

`adr-lint`, `spec-verify`, `adr-context`, the sibling scout, cold review, the review panel, the Proof map,
the mutant, `mutation-audit`, `codex-advise`, `arch-lint`, `corpus-chaos`, the Verification Log, the completion
proof. A postmortem only when the failure is material or the second member of one class.

## How it ends

The break case of step 4 is a neighbour the change treats differently (`execution` "Verify").
Report `PoC result: works / fails how; waits main`. Never `done`, never `Accepted`. PoC commits stay on the
task branch and never reach the gate; only the READY lane enters the landing step. Stop for a human only for
an irreversible step: a delete, or a production write outside an agreed plan. A branch, a commit and a door
need no asking.
