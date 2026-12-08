# ADR-080 Tasks

Implementation tasks for ADR-080: No hook waits on the artifact pass. See the parent ADR for the decision.

**Source of truth:** the task files' `Depends-on` / `Produces` / `Consumes` / `Covers` headers.
This README is a derived index — when it disagrees with a task file, the task file wins and the
README must be regenerated.

## Execution Order

| Order | Task | Depends-on |
|-------|------|------------|
| 1 | T1 | none |

## Task Index

| ID | Title | Status | Covers | Acceptance |
|----|-------|--------|--------|------------|
| T1 | No hook starts the artifact pass | done | F-1, F-2, F-3, F-4, F-5, F-6, F-7, F-8, UC1-S1, UC1-S2, UC1-S3, UC1-S4, UC2-S1, UC2-S2, UC3-S1, UC3-S2 | `node --test tests/hook-no-artifact-pass.test.mjs` (one named test passes) |

## Contract Coupling

| Producer | Contract | Consumer(s) | Ordering note |
|----------|----------|-------------|---------------|

## Notes

- Every test these tasks turn green was committed as node:test `todo`. Each task's first step removes `todo` from its own tests before recording the red run.
