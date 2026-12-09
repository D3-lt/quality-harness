# adrlint (Go port of plugin/bin/adr-lint)

Up: `../docs/port/00-index.md` (the package cut, parity traps, port order, smoke gate).

One package per bounded part, each owned by one agent; pure logic in plain funcs (one In struct, one Out struct), every outside
call (files, git, env, time, stdout) behind a wrapper with a Real and a Fake, passed in. Fixtures beside each package in testdata/,
taken from the real corpus or from Python's own output (`python3 -c ...`), never invented. The gate: `go test ./...` plus
`../docs/port/golden/compare.sh` (Go output == Python output byte for byte over docs/port/golden).

## Index
- textx/ | port | 2026-12-08 | ttl=3 | ptr=textx/ | Python-compatible text: strip set, splitlines, split_lines, \s \d \w classes, code points
- grammar/ | port | 2026-12-08 | ttl=3 | ptr=grammar/ | record grammar: headings, fences, sections, header fields, tables, log rows, status
- report/ | port | 2026-12-08 | ttl=3 | ptr=report/ | Findings, grouping, verdict line: the one ordered writer
- corpus/ | port | 2026-12-08 | ttl=3 | ptr=corpus/ | file, git and env access behind Real and Fake
- bundle/ | port | 2026-12-08 | ttl=3 | ptr=bundle/ | reads a frozen corpus (tar.gz) so a fixture never reads the live repo
- checks/ | port | 2026-12-08 | ttl=3 | ptr=checks/ | the checks, pure over a corpus snapshot
- testlookup/ | port | 2026-12-08 | ttl=3 | ptr=testlookup/ | finding test definitions per language
- recordfs/ | port | 2026-12-08 | ttl=3 | ptr=recordfs/ | placing a record on disk: recognised as a record, git root, home-shown paths, OS reasons, gate identity, pathlib helpers
- cmd/adr-lint/ | port | 2026-12-08 | ttl=3 | ptr=cmd/adr-lint/ | flags, wiring, exit codes
