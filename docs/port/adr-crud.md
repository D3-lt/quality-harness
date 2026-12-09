# adr: the one writer of an ADR corpus's structure (PoC)

Up: `docs/port/00-index.md`. Lane: PoC, branch `poc/adr-crud` (on `poc/adr-index`). Code: `go/adrdoc` (the model:
parse, canonical emit, header/section/table edits), `go/ixfile` (the index file's grammar, checksum, lock, map; shared
with adr-lint), `go/cmd/adr` (the commands). Measured 2026-12-08 on the shared 32-core host over this repository's
corpus (137 records, 413 task files, 133 tasks READMEs).

## Promise

`adr` is the one writer of ADR structure: every command writes markdown in the exact format the corpus uses today,
updates the derived tasks/README.md row, and updates adr.index, all under one flock; any file it writes passes
`adr-lint` structurally; a file changed by hand (sha differs from the index) is detected and the command refuses to
overwrite it until `adr normalize <path>` reads it, re-emits it in canonical form and shows the diff. Deferred:
retire/supersede flows, multi-repo.

As built, three words of that promise are narrower than they read:

- "atomically": each file is written by temp file and rename, the index last, all under the lock. Several files of
  one command are not one transaction: a crash between the task file and the README leaves the README as it was, and
  a file written but not yet indexed then reads as changed by hand until `adr normalize` admits it. Nothing is lost.
- "passes adr-lint structurally": shown, not proved by construction. A scratch repository where every command was
  applied lints `[PASS]` exit 0 (below). Prose set through `set-section` can still draw content advice (an Out of
  Scope bullet with no disposition: advice, exit 0), and a skeleton is only as lint-clean as the lint of today.
- "shows the diff": the diff is of the layout normalize changes. A hand edit of content in a file that is already
  canonical shows no diff: normalize says the bytes differ from what the index held (both shas) and admits them. The
  index keeps shas, not old contents.

## The canonical format (adrdoc)

One model for a record, a task file and a tasks README: a `# ` title, a head (headers and any prose before the first
`## `, verbatim), and `## ` sections (heading, body verbatim). Headings inside a code fence are body, read with the
lint's own `grammar.FenceOpened`, `FenceCloses` and `Heading`. Canonical layout: one blank line after the title,
after the head and between sections, one after a heading, no blank lines at the edge of a body, one final newline.
A tool-written log (Verification Log, Mutation Log) keeps its layout under the heading: adr-verify itself writes both
(entries directly under the heading in 325 Verification Logs and 270 Mutation Logs, after one blank line in 19 and
65, counted with awk over the task files), so normalizing it would edit evidence. A carriage return, a byte order mark
or a file not starting with `# ` is a shape the model refuses: such a file is never rewritten.

Round trip over the corpus (`go test ./adrdoc -run TestCorpusRoundTrip -v`, and again through the binary:
`adr --dry-run normalize` on every file of a scratch clone answered "canonical" for 667 of the 683):

| kind | canonical (normalize is a no-op) | not, and why |
|---|---|---|
| records | 132 of 137 | ADR-043, ADR-044, ADR-052, ADR-053, ADR-144: a doubled blank line between two parts |
| task files | 405 of 413 | ADR-036 T1 (no blank after `## Goal`), ADR-052 T1 and T2, ADR-121 T6, ADR-131 T3 (doubled blank), ADR-060 T6 (a Tests row sits directly under `## Reachability`: a misplaced row, a real defect), ADR-092 T7 (no blank after `## Risks`), ADR-131 T2 (a table runs straight into `## Invariants`) |
| tasks READMEs | 130 of 133 | ADR-043, ADR-044, ADR-045: a doubled blank line |

For every one of the 16, the canonical form changes blank lines only: the test asserts every line with text survives,
in order, and that the canonical text is a fixed point.

## Commands

All take `--help`, `--dry-run` (print the diff, write nothing, index included) and `--dir` (default `docs/adr`).
Exit 0 done, 1 refused (stderr says why and what to run), 2 usage or could not run.

| command | writes | refuses |
|---|---|---|
| `adr new "<title>"` | `ADR-<next>-<slug>.md`, every template section, Status Proposed, today's date | a title on two lines or empty |
| `adr task add ADR-N "<title>"` | `tasks/T<next>-<slug>.md` (every header and section of the task template) and its Task Index row, the README created if absent | an unknown record, a README with no Task Index table |
| `adr status set ADR-N <s>` | the `**Status:**` header | a word the lint's status vocabulary does not read; a move outside the table (draft -> proposed/withdrawn; proposed -> draft/accepted/rejected/withdrawn; accepted -> deprecated/withdrawn; graveyard final); Superseded (deferred flow) |
| `adr status set ADR-N/Tn <s>` | the README row's Status cell only, every other byte of the row kept; a terminal word (withdrawn, superseded, abandoned, cancelled) also as the task file's `**Status:**` | done without an exit-0 Verification Log entry bound to the current fence's digest, and (unless `TaskNeedsMutant` says test-only) a killed mutant bound to it; blocked without `**Blocked-on:**`; done and terminal are final |
| `adr link ADR-N/Tn depends_on ADR-M/Tk` | Depends-on (`Tk` in the record, `ADR-M/Tk` across records) | itself, a duplicate, a cycle anywhere in the corpus's task graph (`checks.FindCycle`) |
| `adr tests add ADR-N/Tn <file> "<name>"` | a Tests row (`--verifies`, `--steps`), replacing the template's dash row | a file outside the repository or unreadable; a name `testlookup.ExtractTestNames` does not find in it; a backtick in name or file |
| `adr set-section ADR-N[/Tn] "<S>" < text` | that section's body only | Verification Log, Mutation Log (adr-verify's, CLAUDE.md §4); a missing section; text with an unfenced `## ` line or an open fence |
| `adr normalize <path>` | the canonical form, its diff, the new sha in the index | a file that is not a record, a task file or a tasks README; a refused shape |
| `adr show ADR-N[/Tn]` | (the index, refreshed) | prints the node's statements and every edge into it, N-Quads |

Before any write the command holds the lock and reads the corpus as it is then, so four `task add` at once take T1..T4.
A README row for an existing task is never regenerated whole: the corpus's Acceptance cells are prose ("human-observed:
the stage's sign-off", 250 distinct cells), which a row rebuilt from the task file would overwrite.

## The structure in adr.index

The same file as the verdict index (`docs/port/adr-index.md`), `$(git rev-parse --git-common-dir)/quality-harness/adr.index`,
same format line and checksum line, same lock file (adr takes it blocking, adr-lint non-blocking). The grammar moved to
`go/ixfile`; adr-lint's decode keeps `<a:>`/`<w:>` statements as read and its encode writes them back. One graph per
worktree, named `<w:sha256(top)[:16]>`: `<a:ADR-007>` (kind, path, sha, title, status), `<a:ADR-007/T2>` (kind, path,
sha, title, status, `task_of`, `depends_on`, `tests "file::name"`), `<a:ADR-007/README>` (kind, path, sha, `readme_of`).
Every other line of the file is carried through in order.

A file's node is rebuilt when the file is trusted: just written, unchanged since indexed, or new to the index and
canonical. A file changed by hand keeps its old node (and old sha), so the change stays visible to the guard until
normalized. The first command in a clone indexes every canonical file (`adr show ADR-147/T1` in a fresh clone: 0.18 s
wall, 5110 statements).

Measured with the verdict index in the same clone: adr-lint `--batch` over the 137 records wrote 411 verdict statements
beside adr's 5110; a second batch, an index-off batch and a batch after adr rewrote the file all printed byte-identical
output, the last one warm (0.22 s).

## Proved (run for real)

- Scratch repository (a space in its path): `new`, `task add` x2, `link`, `tests add`, `set-section` (with a fenced
  `## ` line), `status set` (task partial, record Accepted), a second record with four concurrent `task add`, a
  cross-record `link`: `adr-lint` on each record `[PASS]`, exit 0.
- `go test ./cmd/adr` (a real git repository under a path with a space; `go test ./...` of the module green): every
  command's file is canonical; each refusal below exits 1 with its reason and leaves every file byte-identical.
- Mutants, one run each: `guard` returning nil fails the hand-edit and unindexed-file tests; the lock removed fails the
  concurrent test (two adds took one number).

## Falsification

| attempt | result |
|---|---|
| write a Verification Log (or Mutation Log) through set-section | refused, "tool-written by adr-verify" |
| pending -> done with no evidence | refused, "no exit-0 entry of the current Acceptance fence" |
| Accepted -> Proposed | refused, "not a legal move (from accepted: deprecated, withdrawn)" |
| T1 depends_on T2 when T2 depends_on T1; the same across two records | refused, the cycle printed |
| a title `Parallel 1 \| with \`code\` and *stars*` | README cell `Parallel 1 \| with \`code\` and *stars*`, five cells, lint PASS |
| a repository path with a space | every command works |
| a hand edit of an indexed file, then a command | refused, both shas and the normalize command named; the file untouched |
| a non-canonical file the index never saw (ADR-043 in a clone) | refused until normalized |
| set-section text with `## Smuggled`, or an unclosed fence | refused |

What could have made this look green while wrong: the lint verdicts above are adr-lint's own, on a corpus adr wrote, so
a skeleton that the lint happens to accept today passes; the round trip counts come from the same `Canonical` function
the binary uses (the binary run over the clone agrees, 667); the concurrency test runs four goroutines of one process
(flock is per open file, so they contend as processes do), and the scratch run used four processes; nothing here ran on
Windows, where the lock refuses and so every write command exits 2.

## Known limits, deferred

- Retire and supersede (Superseded needs the record that supersedes it), multi-repo.
- Windows: no lock, so no writes (`ixfile.Lock` refuses).
- README tables other than the Task Index (Execution Order, waves, Contract Coupling) are not regenerated; `link`
  does not re-level a wave table, so a wave/order finding from adr-lint is possible after a link.
- Consumes edges are not part of the cycle check (`checks.DagEdges` reads them inside one record; adr-lint still does).
- The index keeps shas, not contents: normalize cannot show a content diff of a hand edit.
- A file written but not indexed (crash between the two) reads as changed by hand until normalized.
