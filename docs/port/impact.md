# impact: test selection by changed files

Up: `docs/port/00-index.md`. Rule: the harness works for any language; a task ends by running the tests the change can reach, not the suite. The pre-merge gate still runs the full suite once.

## Interface (one for every language)

`impact.Run(In{Repo, Base, Head, Files, Outside}) (Out, error)`

- In: the repository root, the two refs, the changed files (repo-relative, slash paths). `Outside` is the port to the world (go list, git diff); nil means Real, tests pass Fake.
- Out: `Tests []{Pkg, Name, Why, Fallback, Constrained}` (every test with the reason it was picked: "calls Add", "calls Total -> Add", "same directory as web/app.js"; `Fallback` marks a test file the fallback adapter found, `Constrained` a Go test in a file the default `go test` may leave out; `qh-impact` runs neither), `Packages` (the Go packages the change reaches, repo-relative dirs), `Fallback` (true when some changed file was not handled by the Go adapter), `Node` (the JS test files), `Unreached` (the changed code files no selected test reaches, sorted; prose files `.md`, `.markdown`, `.txt`, `.rst`, `.adoc` are never in it).

## Adapters

1. GoAdapter. Files in a module (nearest `go.mod` above the file). Per module: `go list -test` gives each package's imports with the tests' own; a changed file belongs to the nearest ancestor directory that is a package (testdata and embedded files too). The packages reached = the changed ones plus every package that depends on one (the logic of `impact_pkgs` in a multi-host gate runner; its root guards are not copied). `go.mod`/`go.sum` changed = every package of that module.
   Named tests: the changed funcs are the funcs whose line span meets a hunk of `git diff -U0 Base...Head` (go/parser). A test func is picked when it reaches a changed func by name: directly, through package-local calls, or, in a package that imports the changed one, through `alias.Func` (a changed method is matched by its selector name). An external test package (`package foo_test`) is a test of foo: its `foo.Func` and method calls are matched like an internal test's. A change outside any func (type, var, import) picks every test of that package; so does a file that no longer parses or is deleted. A picked test in a file the default `go test` may leave out (any `//go:build` or `// +build` line above the package clause, or a name this platform does not build: a GOOS/GOARCH suffix, a leading `_` or `.`) is marked `Constrained`: run by name it would only print "no tests to run".
2. JsAdapter (ES modules), for the files the Go adapter left. Test files are `tests/**/*.test.mjs|js`; the adapter is off when the repo has none. It builds a static graph: `import ... from './x'`, `export ... from './x'`, `import './x'`, `import('./x')` with a literal, all relative only (`node:` and bare packages are ignored; a specifier resolves as written, then with `.mjs`, `.js`, `.cjs`, `/index.js`). Hidden edges, because a test reads files at runtime: a literal `plugin/bin/<name>` or `plugin/scripts/<file>` anywhere in a file, the segments `'plugin', 'bin'|'scripts', '<name>'`, and `new URL('./x.mjs', import.meta.url)`; a node-shebang file under those paths is parsed for imports too. A test is picked when its closure holds a changed file, or it is itself changed ("reaches F" / "test changed"). `Out.Node` holds these; `qh-impact` prints one `(cd REPO && node --test tests/a.test.mjs ...)` line.
   What escapes: a path built at run time (`path.join(root, name)`, `import(\`./${x}\`)`, fixtures read by directory). A changed file in scope (a `.mjs/.js/.cjs` file, anything under `plugin/bin`, `plugin/scripts` or a `tests` directory) that no test reaches statically goes into `Out.Unreached`; no whole-suite glob is guessed for it (a shell glob `tests/*.test.mjs` misses `tests/sub/`). Other changed files (docs, json) go to the fallback adapter.
3. FallbackAdapter, for every other file: the test files found beside it (`*_test.*`, `test_*.*`, `*.test.*`, `*.spec.*`, `*.bats`) and in a `test`/`tests`/`__tests__` subdirectory. A changed test file is itself picked. A non-Go file directly in a Go package's directory makes the Go adapter run every test of that package, and the non-Go test files beside it are picked the same way. A changed file beside which it finds no test goes into `Out.Unreached`, unless it is prose.

The adapters run side by side: Go takes the files inside a Go module, JS the rest, the fallback what neither reached; Out is their union, sorted. Both Go and JS lines are printed when both languages changed.

## Honest limits

Matching is by name (no type info): a method called through an interface, a function reached by reflection or by a config file is a miss. A miss is caught by the pre-merge full run, never by this tool. The fallback picks files, not test names. Go coverage is judged per package: a changed Go file counts as reached when its package, or a reached package that imports it, has a selected test, so `Out.Unreached` names a changed file of a package with no selected test, not a changed func no test calls.

## Where it is called

`go/cmd/qh-impact` prints the shell for the impact set (`(cd go && go test -run '^(A|B)$' ./pkg)` per package, `node --test` for the JS tests); exit 3 = not applicable (base unresolved, or the change reaches no Go package and no JS test, such as a prose-only change), and exit 3 too, with the reason on stderr and no script, when the fast check cannot vouch for the whole change: it reaches a test only the fallback adapter found (the fast check cannot run those, so a script of the rest would skip a test it identified), or a changed code file is in `Out.Unreached`, or nothing printed would run. The stderr line names them (`N test(s) found that the fast check cannot run: ...; N changed file(s) no selected test reaches: ...; keep the full check`). A fast check that ran no test, skipped one it found, or left a changed file untested is never recorded as a pass; the caller keeps its full check. The changed files are the committed range `Base...Head` and, when Head is `HEAD`, the staged, unstaged and untracked files too (the hunks then come from the merge base against the working tree, an untracked file counting whole), since the fast check certifies the working tree. `plugin/scripts/qh-check.mjs` `checkFacts`: when no `fastCheck` is declared and `qh-impact` is on PATH and applicable, `qh-check --fast` runs `qh_impact_script=$(qh-impact --repo ROOT) || exit $?; set -e; eval "$qh_impact_script"`: a failure of qh-impact itself, or of any printed line, fails the check; otherwise today's behaviour. A declared `fastCheck` always wins.

## Measured on this repo (2026-12-08)

`qh-impact --base C~1 --head C` on a checkout of each of the last 10 commits of `port/jsimpact`; all = `tests/*.test.*` files (394).

| commit | changed | JS tests selected |
|---|---|---|
| c560dfe1 | docs/port/open.md | 0 of 394 (exit 3) |
| 5ce8bb36 | go/cmd/adr-lint/main.go | 0 (Go only) |
| 6872a782 | docs/port/open.md | 0 (exit 3) |
| 281c025f | plugin/scripts/facts-gate-dispatch.sh | 8 of 394 |
| 213ab212 | plugin/bin/adr-lint, impact-command.mjs, go/install.sh, docs | 164 of 394 (adr-lint is named by many tests) |
| 0e987d12 | docs/port/open.md | 0 (exit 3) |
| 0f2ef96f | docs/port/perf.md | 0 (exit 3) |
| 6dc984a5 | 18 Go files | 0 (Go only) |
| 3bff5364 | 6 Go files | 0 (Go only) |
| 447e2982 | merge, 9 Go files | 0 (Go only) |

The fallback adapter still finds the tests beside a changed file such as `.gitignore` or a Python module; the fast check has no runner for them, so whenever it finds any, `qh-impact` exits 3 and names them instead of printing a partial script, also when nothing else is reached. A test counts as a fallback one by how it was found (`Test.Fallback`), never by its directory: one in the directory of a reached Go package would otherwise land in that package's `-run` regex, match nothing and pass unrun.
