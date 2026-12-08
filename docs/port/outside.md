# Outside corpora (adr-lint golden)

Counts only: no text, name or path of these corpora is kept in this repository. The fixtures of the port are all
written for this repository (`fixture-provenance.md`).

- corpus A (2 records): 0 differ.
- corpus B (58 records): 6 differ on the first run, 7 on a re-run, all reorder-only (sorted outputs equal).
- Cause: Python check_readme iterates a set of T-ids (adr-lint 6397-6405), so the order of the "lists 'Tn' but no task file" lines follows the hash seed. Go sorts them (go/checks/readme.go:20). No Go fix: compare should sort that block.
- qh (137 records): 0 differ.
