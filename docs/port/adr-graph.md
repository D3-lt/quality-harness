# adr graph: structural contradictions and candidate pairs (PoC)

## Promise

`adr graph conflicts` (a subcommand of `go/cmd/adr`) reads the corpus through the existing parsers (`grammar`,
`grammar/rows`, `testlookup`, `checks/io`'s Governs reading) and prints every structural contradiction it can prove,
one finding per line with file:line and the two nodes. It never reports a contradiction it did not observe: a place it
could not look is a line marked `UNPROVEN` (CLAUDE.md §3), never silence and never a contradiction.
`adr graph candidates` prints JSON pairs of tasks that share a node (same test, same file or symbol, same spec id) and
pairs of Accepted records that govern a tracked file in common, with the shared nodes, for a later judge.

Deferred: the judge itself. Only its contract and one example prompt exist (`adr-graph-judge.md`).

Narrower than the brief, said here so nothing reads wider than it is:

- The index (`adr.index`) is not read: every run parses the markdown. The queries are fast enough without it (the whole
  corpus in about 2 s, most of it the Governs match over every tracked file).
- "Same governed path" is a record pair, not a task pair: tasks carry no Governs of their own in this corpus.
- "Same symbol" is an identifier named in backticks in an Affected Files row's Why cell, joined with that row's file.
- A skip is observed only on the test itself: a `{ skip: <literal string or true> }` option or a `.skip(` head
  (JavaScript), a `t.Skip` as the first statement (Go), a skip decorator (Python). A conditional skip
  (`{ skip: noGo }`, `{ skip: process.platform === 'win32' }`) is not a skip observed here and is not reported; a skip
  on an enclosing `describe` is not looked for.
- A Tests row naming prose rather than a definition outside JavaScript is UNPROVEN, as adr-lint does not look it up
  either (`checks/io/testsexist.go`).

## Output

```
<query>\t<file>:<line>\t<node A>\t<node B or ->\t<what contradicts>
UNPROVEN <query>\t<file>:<line>\t<node>\t-\t<why it could not look>
# <query>: N contradiction(s), M unproven
```

Exit 0 none, 1 a contradiction, 3 none but something unproven, 2 could not run.

## The queries (`go/adrgraph/queries.go`, each its own function and test)

1. status: a done task depends on a task that is not done; an active task (pending, partial, blocked, in a record that
   is not withdrawn/superseded/rejected/deprecated) depends on a withdrawn/superseded/abandoned/cancelled task or on a
   task of a dead record. A task's status is its file's Status header when it has one, else its README row.
2. tests: a done task names a test that is skipped, missing, or in a missing file; two tasks' current locks (the last
   Verification Log entry carrying a lock, sidecar or inline) hold different digests for one test under one hasher.
3. ownership: two Accepted records' Governs declarations match a tracked file in common (git's list, as adr-lint
   matches them); two active tasks cite overlapping `path:N-M` ranges or name the same symbol of one file.
4. graph: a dependency cycle across records (Tarjan over the record graph the qualified Depends-on entries make); a
   dependency that names no task; a README row with no task file; a task file with no README row.
5. evidence: a done task whose last Verification Log digest differs from the digest of its Acceptance fence now.

## Run on this repository (2026-12-09, branch poc/adr-conflicts)

`adr graph conflicts`, exit 1:

| query | contradictions | unproven |
|-------|----------------|----------|
| load (no status anywhere) | — | 1 |
| status | 2 | 1 |
| tests | 144 (101 skipped, 43 missing) | 69 |
| ownership | 857 (all Governs overlaps) | 0 |
| graph | 1 | 0 |
| evidence | 0 (341 done tasks compared) | 9 |

The ADR-130 retirements: 99 Tests rows of 40 done tasks name a test skipped with `'ADR-130: compulsory check policy
retired'`. An independent script (a regex over `tests/**/*.mjs` and the task tables) found the same 33 tasks among the
done tasks its simpler README reading could see; the 7 more are tasks whose README index has `| Task | File | Status |`.

Checked by hand: ADR-128/T1 names `R1 still names an unchecked tree`, skipped at `tests/r2-retired.test.mjs:35`;
ADR-001/T1 names `a link left pointing at an older version is repointed`, a title no line of
`tests/standalone-link.test.mjs` carries; ADR-100/T5 (done) depends on T4, whose Status is `withdrawn`; ADR-012/T3 has no
Status header and no row in its README's Task Index (T1, T2, T5, T4 only); ADR-009 and ADR-011 both govern
`plugin/bin/adr-lint`.

`adr graph candidates`: 20017 pairs (19512 with `--live`), of which 481 share a test, a symbol or a spec id; the rest
share only an Affected File (`plugin/bin/adr-lint` alone is in hundreds of tasks). A judge should start from the 481.

## Falsification

What could look green while wrong, and what was run against it:

- A reader that sees no status makes the status, tests and evidence queries vacuous. It happened: the first run read
  no README row (they sit under `##` sections), every task had no status, and three queries said 0. Now a task with no
  status is an `UNPROVEN load` line, and the command test asserts a clean corpus prints every query.
- A JavaScript conditional skip counted as a skip (the first run reported 23 such rows); now only literal values count,
  with a clean fixture holding `{ skip: noGo }`.
- The lock and evidence queries found 0 on this corpus; a probe counted what they compared (254 locks, 5839 bodies,
  1177 tests locked by two or more tasks; 341 done fences compared) and each has a dirty fixture it reports.
- Mutants through `go test -overlay` (no tree edits), each killed: the done-on-not-done test, the lock digest compare,
  the line-range boundary (killed only after adding the 20-30 / 10-20 case), the cycle size, the evidence compare, the
  unconditional-skip test, the Go first-statement skip, the `.skip(` head, the prose-row branch, the Accepted filter.

## Limits

- A README with an index shape other than the ones read (`ID` or `Task` column with `Status`, else `ID`) reads as no
  rows: every task then shows as UNPROVEN load and as "no README row".
- Ownership's 857 lines are true overlaps but mostly by design (several records govern `plugin/bin/adr-lint`); the query
  says they share, not that they disagree. That judgement is the deferred judge's.
