---
name: lane-hotfix
description: Run the HOTFIX lane when production is broken now. Use when the smallest reversible fix must go out behind a door today.
---

# Lane: HOTFIX

A gate that blocks a production fix behind a full suite turns a minutes-long outage into hours. Ship the
smallest reversible change first, then pay the ceremony the same day. The test budget is in `quality-policy`.
Find the cause with `quality-harness:debug` first (offline chain on the real input); the live door is the last probe.

## When it applies

Production is broken now. The coordinator writes `HOTFIX` on the first line of the task file.

## What it runs

1. The smallest reversible change, behind a door: blue/green, or a switch back in one step. Name the rollback
   step before you ship.
2. Ship it behind the door and make one probe at the door. Report what the probe returned.
3. At hotfix time write a ledger row "followup due". The gate reads it; without it the lane is only a note.
4. The same day: the red fixture case that reproduces the failure, a short postmortem (symptom, cause, fix,
   lesson, gate that would refuse it, or "none yet"), and a same-day review row. Then the change enters the
   READY lane like any other.

## What it skips

The record before code, `adr-lint`, spec work, the review panel, `codex-review` per commit, `corpus-chaos`, the
release gate for this commit, the full suite. A same-day review row replaces the per-commit review.

## How it ends

The same-day follow-up includes the falsification step of `execution` "Verify".
Report `live, probed at the door; follow-up due today`. Never skip the door or the rollback step. A delete or
a production write outside the agreed hotfix plan still waits for a human's word.
