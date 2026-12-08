// Package testlookup finds test definitions in source text, the way plugin/lib/record.py and
// plugin/bin/adr-lint do, and answers what a Go acceptance command can select.
//
// Words first (docs/port/00-index.md section 6 step 6; leaves record/03.md, record/04.md,
// adr-lint/06.md, adr-lint/07.md):
//
//   - Go test names: `func TestX(` / `func FuzzX(` at a line start, `func (recv) TestX(`, and
//     t.Run("name", ...) quoted names, each only where the position is code, not a comment or
//     a string (a small state machine over ' " ` // and the block comment). Names are deduplicated
//     per matcher and, for the combined list, across the three in the order func, method, t.Run.
//     GoFuncTests, GoMethodTests and GoTRuns also return the offset just after the match.
//   - Python test names and the first body span of each function: Python gets its answer from
//     ast. Here a small def / async def scanner by indentation replaces it (decided in docs/port/00-index.md, open
//     question 1): it reads logical lines (strings, brackets, continuations, comments), builds
//     the block tree, and orders defs the way ast.walk does (breadth first by tree depth, source
//     order inside one depth; an elif is one level deeper, an except handler too). A file Python
//     would refuse (SyntaxError) gives the same empty answer when the scanner notices the damage
//     (unbalanced bracket, unterminated string, a header with no body, a stray indent); other
//     Python-only errors are not noticed.
//   - Go acceptance: one shape only, `go test -v [flags] PKGS 2>&1 | tee SINK && grep -q 'PASS: TestX' SINK`
//     (optionally `! grep -q 'no test files' SINK`). ParseGoAcceptance returns the package scopes,
//     the required PASS names and whether a negated grep rejects "[no test files]", or refuses.
//     GoPackageSelects says whether a scope contains a test file path; the platform comes in as
//     an argument (empty means linux), never read from the process.
//   - GoDirectTestDefinitions reads tracked *_test.go files through an FS (Real: OSFS, Fake: MapFS)
//     and lists, per name, the files that define it as a direct top-level func, after
//     ScanCodeOnly blanked comments and literals.
//
// Python parity traps kept on purpose: offsets are code points (runes), not bytes; \s \w \b
// are the Unicode classes of Python's re; strip and splitlines use Python's whitespace and
// line-break sets; shlex.split follows POSIX mode; `sorted` is by code point.
package testlookup
