# Inspecting a decision corpus

Run either query at the top of a checkout. Both read Git’s tracked files and
unignored additions, print a report, and leave the checkout alone. Neither
runs a check named by a record.

## Find the decisions that cover each path

```sh
qh adr-context --index
qh adr-context --index --json
```

The index groups listed paths by the same matches as `qh adr-context <path>`.
It expands `Governs` paths, directories and globs and includes the
`Affected Files` of owned tasks. Each matching path appears once in the JSON
`paths` array. The arrays `governing`, `graveyard` and `unproven` give the
record files by standing, including the effect given by an archive catalog.
`unresolved` lists unmatched declarations and unsupported matcher types.

## Check amendment notices and enforcement declarations

```sh
qh adr-context --audit
qh adr-context --audit --json
```

This repository's Linux Go job runs the audit with the freshly built
executable. Missing notices or an incomplete reading stop that job.

The audit checks active, unfrozen ADRs. For example, a new ADR-027 might
declare `**Invalidates:** ADR-001, ADR-004 — only the installation rule`.
Both targets can keep their status and add a header like
`**Current scope:** ADR-027 amended the installation rule.`
If a target has an ADR table in the adjacent `README.md`, name ADR-027
in that target’s row as well.

Use a leading ADR number, a comma or `and` list, or one bullet per target
under the header. The audit also reads explicit clauses such as
`ADR-001’s installer; ADR-004’s templates` and `ADR-001 — installation. ADR-004 — links.`
It skips `none`, spec references, citations in explanatory prose and fenced
examples. It looks for the source ID in a target’s title, status, current
scope or amendment header. A body citation or a cross-reference cannot
supply the notice. Ordinary `adr-lint` retains its leading-token rule.

`missing` lists absent targets and missing record or catalog notices.
`enforcement` distinguishes absent or empty declarations, bare `None` and
`None — <reason>` with a supplied explanation. These are informational
under [ADR-009](adr/ADR-009-a-decision-names-what-enforces-it.md).
Use `adr-lint` to resolve named checks.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Complete query with no missing target or notice |
| 1 | The audit found a missing target or notice, even if other checks were incomplete |
| 2 | Invalid arguments or no working directory |
| 3 | Incomplete query, including unreadable records or ambiguous targets |

Both JSON reports give the corpus view in `look` and `read`. A failed Git
listing yields `UNPROVEN` and a null count. A partial result keeps the
observations made and names the gaps in `unproven`.
