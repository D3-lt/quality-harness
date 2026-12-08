# Status of the port and what is left
Up: `README.md`

## Done
- `go/cmd/adr-lint`: every check of the Python gate, byte-equal output. `docs/port/golden/compare.sh` over this repository's 137
  records: 0 differ (Python ~29 s with 8 processes, Go ~2.5 s in one process); two outside corpora (58 and 2 records): 0 differ;
  the negative fixtures (`golden/negative`, including paths that are not regular files): 0 differ; a run with 1 worker and with
  32 workers prints identical bytes.
- The door: `plugin/bin/adr-lint` runs `plugin/bin/go/adr-lint` when `go/install.sh` built it beside the exact Python file
  (`adr-lint.pysha`); `QH_ADR_LINT=py` keeps Python, `QH_ADR_LINT=go` refuses without a fresh build. `--batch LISTFILE` lints a
  list in one process and exits with the worst code; `corpus-probe` uses it and falls back to one process per record.
- `qh-impact` (Go packages and ES modules), `qh-drift static` and `qh-drift dynamic`: see `impact.md`, `drift.md`,
  `drift-dynamic.md`.
- Workflow: lanes (`lane-poc`, `lane-hotfix`), a mutant only for non-test changes, the test budget and the outside-behind-a-fake
  rule in `quality-policy`, the `debug` skill, the artifact pass moved into `pre-merge-gate.sh`, `QH_ADR_LINT_DEFER`.

## Known approximations
- Go's `\b` is ASCII; Python's is Unicode.
- A Python-only regular expression in a fence's `-run` pattern cannot be compiled by Go and is read as selecting the test.

## Possible next steps
- Split a single record's evidence loop across workers (the longest record now bounds a batch run).
- Retire the Python gate once the Go build has shipped for a release with no reported difference.
- `qh-drift static` findings on this repository's own JS tests are many (child processes and environment reads in CLI tests are
  often the thing under test): decide which deserve a fake and silence the rest with `qh-drift: ok <why>`.
