# Outside runs, attested

## Latest archived runs by platform

The table shows the last recorded date per OS, then the highest plugin
version on that date. Both Windows corpora share that revision. These runs
predate v4.0.0 and cover only the revisions linked here.

| OS | Date | Plugin | Counts by corpus |
|---|---|---|---|
| macOS | 2026-11-04 | 3.8.69 | [Laravel / React](2026-11-04-laravel-react-monorepo-3.8.69-0744f78.json) |
| Windows | 2026-11-10 | 3.8.74 | [ADR archive](2026-11-10-windows-go-adr-archive-3.8.74-b54bccf.json), [tool records](2026-11-10-windows-go-tool-records-3.8.74-b54bccf.json) |

Keep the underlying files. Earlier decisions link to individual runs, and the
release check reads every relevant attestation so that a later clean result
cannot hide a reported regression.

## Recording a run

`scripts/release-evidence.mjs` requires fresh outside evidence when reader files or
native production inputs change after a tag. `scripts/native-source.mjs` defines
the input paths, including the Go packages and embedded data linked into the CLI.
An attestation must cover every reader change in the revision being released
(CLAUDE.md §18 and §13.5, ADR-131).

**What goes here is an attestation, never the report.** A probe report over another repository is
that repository's content — record ids, task names, its check command — and this repository never
commits anything derived from another corpus (CLAUDE.md §6). The attestation carries only what the
release question needs:

```json
{
  "date": "2026-09-23",
  "at": "<full sha of the commit whose readers were run>",
  "plugin": "<plugin.json version at that commit, or the installed version>",
  "kind": "probe | hand",
  "probeSha256": "<probe.sha256 from the report, when kind is probe>",
  "readers": "<digest of the executable or historical installed readers>",
  "native": {
    "look": "ok", "at": "<full source sha>", "sources": "<native-input sha256>",
    "run": "<landing CI run id>", "asset": "<target asset name>", "sha256": "<executed binary sha256>"
  },
  "platform": "<Go OS and architecture>",
  "node": null,
  "python": null,
  "go": "<Go version of the executable>",
  "corpus": { "records": 0, "undecided": 0, "tasks": 0, "taskDirectories": 0 },
  "couldNotRun": 0,
  "disagreements": 0,
  "readinessUnproven": 0,
  "look": "ok | PARTIAL | UNPROVEN",
  "notCompared": 0,
  "verdictChanges": { "compared": 0, "passToFail": 0, "failToPass": 0 },
  "runner": "<who ran it, without naming a person or a machine>",
  "found": "<one line: what was reported, or 'nothing new'>"
}
```

`at` is the field the tool reads: a run counts for a release only when `at` is after the last tag and
reachable from the sha being released — a run at the tag itself ran the OLD readers. Everything else
is for the person reading the record. One file per run, named `<date>-<platform>-<corpus label>.json`;
the label is yours, not the corpus's real name if that would identify it.

A finding a run confirms changes the reader and lands in a fixture corpus; the rule, and the sweep
that checks it, are in `/quality-harness:corpus-chaos`.

Run `/quality-harness:corpus-chaos`, then use
`qh corpus-probe --attest <label> <report.json> --since <earlier.json>` on the saved report.
An installed release identifies its source commit through the verified CI binary manifest.
If the probe cannot establish that identity, it sets `at` to `null` and explains why in
`atReason`. Fill in `found` after reviewing the report.

`verdictChanges` (ADR-082) counts the adr-lint verdicts that moved since `--since`, the same runner's
earlier report of the same corpus: `compared` records, `passToFail` that left PASS, `failToPass` that
reached PASS. It is `null` without `--since`, or when the two reports cannot be compared. A PARTIAL
pair is compared over the records both runs read (ADR-089): a record is compared when both reports
list it and at least one run gave it a verdict, and every other record listed in either report is
counted in `notCompared`, which is `null` exactly when `verdictChanges` is. `look` is the run's look,
the worse of the report's and work-next's, or `null` when the report carried none. From plugin 3.8.0,
release-evidence counts an attestation only when `verdictChanges` is an object with `passToFail` 0;
one taken against a report from the last tag serves. A `look: PARTIAL` attestation counts only beside
one whose `look` is `ok` (ADR-089 Alternative (d)), and the release reason names its look and its
`notCompared`.

`corpus.records` counts the records a reader acts on; `corpus.undecided` (from plugin 3.8.13) counts
the records it found and holds back — a plan, or a Status no reader acts on — so a corpus whose only
record is Proposed reads `records: 0, undecided: 1` rather than an empty corpus (BACKLOG §362). An
attestation from an older probe has no `undecided`, which says nothing either way.

How to file one (ADR-070): save the peer's message, whatever surrounds the JSON, and run
`node scripts/attest-import.mjs <message-file>` (or `-` for stdin). It files the one attestation in
the message under `<date>-<runner>-<plugin>-<at, 7 characters>.json`. A Go
probe runs all readers in the same executable, so `probeSha256`, `readers` and
`native.sha256` must all match the CI asset for the reported platform. The
importer checks the plugin version and native production inputs at `at` in Git.
For historical probes without a `go` field it checks the script and reader
digests at that revision. Unknown keys and duplicate runs are refused.
`--check` verifies without writing. Exit 3 means the check could not be completed.
A `kind: hand` attestation, with no digest to check, is still written by hand. A release counts it when it keeps to the keys
above and names a full commit in `at`.

From ADR-131 onward, `native` binds the actual executed bytes to committed production inputs and the named landing CI
artifact. The probe pins one absolute executable before entering scratch state, then checks its identity again at the end.
Import verifies the source digest against Git and the target checksum against the successful full landing workflow.
Keep the fetched `SHA256SUMS.txt` beside the candidate binary when running a source candidate on another machine.
A local build, legacy checksum-only cache, missing manifest, changed binary or unavailable CI identity cannot vouch
for native coverage. Earlier attestations retain their original semantics and cannot cover later native reader edits.

**With every outside run, ask for the ledger counts too** (ADR-081, ADR-084). Run
`qh ledger-report --json` from the runner's repository root using the installed plugin (it reads that repository's own
`.git/quality-harness/` ledgers). It prints counts only — skills invoked, same-tree skips with an estimated
saving, checks run — and says UNPROVEN for a ledger it could not read whole. Paste it into the release's
BACKLOG entry; it is not an attestation and is never filed here.
