# A short task for a small change

This pilot is opt-in per task. The [standard template](../plugin/templates/task-template.md)
stays the default. Start from the example below, give the file its usual task ID
and add a pending row to the task directory's README.

Put `**Format:** compact` on its own line in the header before the first `##`
section. Use it once. An invalid or repeated declaration keeps the standard
checks. A marker quoted, fenced, commented out or in the body has no effect.

````markdown
# Task ADR-001-T1 — Add a cart item

**Format:** compact

## Goal

`Add` appends a price in cents without changing the input length.

## Affected Files

| File | Change | Why |
|---|---|---|
| `internal/cart/cart.go` | edit | implement `Add` |
| `internal/cart/cart_test.go` | edit | cover the original and returned slices |

## Acceptance

```bash
grep -q '^func TestAdd(' internal/cart/cart_test.go && go test -count=1 ./internal/cart
```

## Tests

| Test name | File | Verifies | Covers |
|---|---|---|---|
| `TestAdd` | `internal/cart/cart_test.go` | only the returned slice grows | none |

## Verification Log

## Mutation Log
````

Keep the headings above. Compact mode skips reminders for missing optional
headers and sections. Declare real dependencies, input and output contracts,
and spec coverage as usual. If sibling tasks use `## Reachability`, include
it here too. A supplied `## Ordered Steps` still needs a failing test first.

A task without a proof map still gets the nonblocking `UNRUN` notice from
[ADR-018](adr/ADR-018-every-ordered-step-names-its-proof.md). If you declare
`**Proof map:** v1`, include the numbered steps and their proof links.

Write the failing test before the implementation. Leave both logs empty for
`adr-verify` to populate. The usual evidence rules for `done` apply, including
a killed mutant against the current Acceptance for this code change.
