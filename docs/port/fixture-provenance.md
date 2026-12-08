# Fixture provenance
Up: `docs/port/00-index.md`

Every tracked fixture of the Go port, file by file: where it came from and which case it exercises. Origins:
`project-owned` = written for this repository or copied from it; `generated` = written by a script of this repository
from project-owned inputs (the Python reference's answers, or a copy the script makes); `outside-derived` = taken from
a repository this project does not own.

## Result

- Outside-derived: 32 Go and 24 Python test inputs of `go/testlookup/testdata` (plus their
  56 copies under `body/`). All are removed and replaced in `d34cb753` by files written
  here that exercise the same construct (table below); the Python reference regenerated `fixtures.json` and
  `body_fixtures.json`, and the Go tests compare against it.
- `go/checks/io/testdata/world.json.gz` held an absolute home path and, in its recorded git listing, the names of
  those inputs. It and `fixtures.json.gz` beside it were recorded again from a clean clone in `af9b31c6`.
- Now: 159 project-owned and 236 generated files, 0 outside-derived.
- The port was also cross-checked over corpora outside this repository; only counts are kept (`outside.md`), never
  their text.

## How it was enumerated

- `git ls-files 'go/**/testdata/**' 'docs/port/golden/**'`: every row below.
- Each `testlookup` input blob looked up in this repository's history: `git log --all --find-object=<blob>`; only
  `py/00` and `py/01` were found (in `tests/fixtures`); the other inputs had no source here.
- `git grep -niE` over `go`, `docs/port` and `tests/fixtures` for names of other projects and home paths, and the
  same over every `.gz` fixture through `zcat`: hits only in the `testlookup` inputs and in `world.json.gz`.
- The `corpus.tar.gz` members against `git log --all --name-only -- docs/adr`: all found.

## Replaced inputs

| Removed | Replacement | Case kept |
|---|---|---|
| `go/01_*_test.go` | `01_one_subtest_test.go` | external test package, helpers before tests, raw strings, one inline `t.Run` with an empty closure |
| `go/02_*_test.go` | `02_range_subtest_test.go` | `t.Run(variable, ...)` inside a `range` loop (indented subtest), raw strings |
| `go/03_*_test.go` | `03_internal_skip_test.go` | internal package, `range` over a map, `t.Skip`, a recursive non-test helper after the tests |
| `go/04_*_test.go` | `04_helper_vectors_test.go` | `t.Helper` helper, raw strings concatenated with `+`, loop over cases |
| `go/05_*_test.go` | `05_goroutine_select_test.go` | goroutine started in a test body, `select` with two cases, helper with `t.Helper` |
| `go/06_*_test.go` | `06_benchmarks_test.go` | two one-line `Benchmark` functions with aligned braces, empty one-line tests, a test split over two lines with an empty body |
| `go/07_*_test.go` | `07_raw_heavy_test.go` | many raw strings holding braces, quotes, `//` and a backslash; a raw string that spells a `func Test...` line |
| `go/08_*_test.go` | `08_build_tag_no_tests_test.go` | `//go:build docker` file with no `Test` function: helpers only, struct tags in backticks, a multi-line raw constant |
| `go/09_*_test.go` | `09_method_one_line_test.go` | a one-line method with `;` and `defer`, goroutines in a loop |
| `go/10_*_test.go` | `10_internal_helper_test.go` | internal package, helpers before the tests, nested loop in a helper |
| `go/11_*_test.go` | `11_tempdir_variadic_test.go` | helper with an inline interface parameter and a variadic, `t.TempDir` |
| `go/12_*_test.go` | `12_testmain_methods_test.go` | `TestMain`, an interface and value-receiver methods taking `*testing.T` that are not tests, empty one-line tests |
| `go/13_*_test.go` | `13_custom_tag_test.go` | a custom build tag (`integration`), one end-to-end test that builds a binary |
| `go/14_*_test.go` | `14_long_names_test.go` | very long test names, `t.TempDir` twice |
| `go/15_*_test.go` | `15_cleanup_closure_test.go` | build tag, one test, a `t.Cleanup` closure whose comment holds `}` and `{` |
| `go/16_*_test.go` | `16_closure_helper_test.go` | a `func(t *testing.T)` closure passed to a helper, helpers between tests |
| `go/17_*_test.go` | `17_fake_methods_test.go` | a fake with pointer-receiver methods (not tests), a variadic constructor, a goroutine with an argument |
| `go/18_*_test.go` | `18_receiver_helpers_test.go` | helpers that are pointer-receiver methods taking `*testing.T`, multiple named results |
| `go/19_*_test.go` | `19_raw_json_test.go` | a raw JSON literal per argument, raw strings holding a backslash pair |
| `go/20_*_test.go` | `20_golden_format_test.go` | golden-file test with `t.Skip(err)`, `range` over a map |
| `go/21_*_test.go` | `21_nested_range_test.go` | internal package, one test with three nested loops |
| `go/22_*_test.go` | `22_plain_internal_test.go` | internal package, plain tests, no helpers |
| `go/23_*_test.go` | `23_small_helper_test.go` | one small helper, three short tests |
| `go/24_*_test.go` | `24_nested_subtests_test.go` | build tag, `TestMain`, a slice of fixtures, `t.Run(s.driver)` with seven literal `t.Run` nested inside, `t.Setenv`, value-receiver methods after the tests |
| `go/25_*_test.go` | `25_one_line_tests_test.go` | seven empty one-line tests in a row, a one-line function with `;` at the end of the file |
| `go/26_*_test.go` | `26_variadic_helper_test.go` | variadic helper, a composite literal in a `range` header, a one-line function at the end |
| `go/xframe_test.go` | `x1_vectors_test.go` | internal package, test vectors read from files, two `range` loops |
| `go/xserver_test.go` | `x2_table_subtests_test.go` | `[]struct` table tests with `t.Run(tt.name)`, a map ranged into `t.Run(name)`, `t.Cleanup` closures, many helpers, `defer`/`recover` |
| `go/xstorage_test.go` | `x3_table_run_test.go` | a `[]struct` table with `t.Run(c.name)`, `t.TempDir` |
| `go/xtesttimes_test.go` | `x4_map_param_test.go` | a helper taking a map and returning two named results |
| `go/xtranslate_test.go` | `x5_import_scan_test.go` | a test that parses the package's own files, map literal in a `range` header |
| `go/xwildcard_test.go` | `x6_external_import_test.go` | external test package importing a module path, a struct literal with a func field |
| `py/02_*.py` | `02_class_param_tmp.py` | class-level marker, `parametrize` on methods, a `def` nested in a method, `tmp_path` |
| `py/03_*.py` | `03_classes_with_blocks.py` | five classes under markers, `with` blocks inside test bodies |
| `py/04_*.py` | `04_monkeypatch_classes.py` | `monkeypatch` with a lambda, four marked classes, non-ASCII in a class docstring |
| `py/05_*.py` | `05_fstring_heavy.py` | f-strings in asserts and messages, `{{` escapes, `!r`, `=` specifier |
| `py/06_*.py` | `06_many_top_tests_raises.py` | a helper class that is not a test class, many top-level tests, `pytest.raises` in `with`, non-ASCII keys and emoji |
| `py/07_*.py` | `07_mock_decorators_unicode.py` | stacked `@patch` decorators (one to three) on top-level tests, `@patch.dict`, a lambda, box-drawing output |
| `py/08_*.py` | `08_tmp_path_tests.py` | ten top-level tests each writing under `tmp_path`, escaped quotes in a string |
| `py/09_*.py` | `09_long_docstrings.py` | long docstrings, one holding a `def test_...` line; single-quoted docstring; two context managers in one `with` |
| `py/10_*.py` | `10_three_test_classes.py` | three test classes with five short methods each |
| `py/11_*.py` | `11_eight_small_classes.py` | eight small test classes |
| `py/12_*.py` | `12_yield_fixture_unicode.py` | `@pytest.fixture` with `yield`, a `@contextlib.contextmanager` helper, names in Lithuanian, Japanese, Greek, Cyrillic and Arabic |
| `py/13_*.py` | `13_two_helpers.py` | two helpers at the top, four tests, `with` blocks |
| `py/14_*.py` | `14_unicode_literals.py` | short tests whose literals are almost all non-ASCII (many scripts, combining marks, emoji) |
| `py/15_*.py` | `15_with_heavy_mock.py` | nested `with mock.patch(...)` up to three levels, a lambda side effect, `pytest.raises` |
| `py/16_*.py` | `16_classes_unicode.py` | two classes whose methods hold non-ASCII queries, lambdas as sort keys |
| `py/17_*.py` | `17_fstring_unicode_semicolon.py` | f-strings with non-ASCII and nested quotes, a line ending in `;`, a multi-line f-string in parentheses |
| `py/18_*.py` | `18_small_raises_mock.py` | four small tests with `pytest.raises` and `mock.patch` |
| `py/19_*.py` | `19_seven_classes.py` | a non-test class with methods, then seven test classes with three methods each |
| `py/20_*.py` | `20_docstring_fstring.py` | long docstrings holding braces, f-strings, `try`/`finally` in a test |
| `py/21_*.py` | `21_nested_def_in_method.py` | a `def` nested in a method with its own docstring, `mock.mock_open` |
| `py/22_*.py` | `22_many_tests_unicode_mock.py` | many short tests with `mock.patch` around `input`, non-ASCII prompts and answers |
| `py/23_*.py` | `23_multiline_signature_if.py` | method signatures over several lines ending in `):`, a top-level `try`/`except` block, `monkeypatch` |
| `py/24_*.py` | `24_patch_decorators_unicode.py` | `@patch` stacks with keyword arguments (`create=True`), `@patch.object`, non-ASCII messages |
| `py/25_*.py` | `25_class_docstrings.py` | one class, two methods, docstrings at class and method level |

Each removed input's copy under `body/` (`body/go_<name>`, `body/py_<name>`) went with it.

## Every fixture

| Path | Origin | Case | Evidence |
|---|---|---|---|
| `docs/port/golden/compare.sh` | project-owned (tooling) | golden script | part of this port |
| `docs/port/golden/negative/code-done-without-mutant.expected` | generated | expected Python output of a negative corpus | `negative/run.sh --save` |
| `docs/port/golden/negative/code-done-without-mutant/docs/adr/ADR-001-cart-totals-are-integer-cents.md` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/README.md` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T1-add-items.md` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T2-remove-items.md` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/go.mod` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/internal/cart/cart.go` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/internal/cart/cart_test.go` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/code-done-without-mutant/internal/money/doc.go` | project-owned (written here) | negative corpus `code-done-without-mutant` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log.expected` | generated | expected Python output of a negative corpus | `negative/run.sh --save` |
| `docs/port/golden/negative/done-without-log/docs/adr/ADR-001-cart-totals-are-integer-cents.md` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/README.md` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T1-add-items.md` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T2-remove-items.md` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/go.mod` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/internal/cart/cart.go` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/internal/cart/cart_test.go` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/done-without-log/internal/money/doc.go` | project-owned (written here) | negative corpus `done-without-log` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done.expected` | generated | expected Python output of a negative corpus | `negative/run.sh --save` |
| `docs/port/golden/negative/lane-poc-done/docs/adr/ADR-001-cart-totals-are-integer-cents.md` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/README.md` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T1-add-items.md` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T2-remove-items.md` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/go.mod` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/internal/cart/cart.go` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/internal/cart/cart_test.go` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/lane-poc-done/internal/money/doc.go` | project-owned (written here) | negative corpus `lane-poc-done` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/pending-no-tasks/docs/adr/ADR-001-proposed.md` | project-owned (written here) | negative corpus `pending-no-tasks` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/docs/adr/ADR-001-cart-totals-are-integer-cents.md` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/README.md/keep` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T1-add-items.md` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/go.mod` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/internal/cart/cart.go` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/internal/cart/cart_test.go` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/readme-is-dir/internal/money/doc.go` | project-owned (written here) | negative corpus `readme-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/run.sh` | project-owned (tooling) | golden script | part of this port |
| `docs/port/golden/negative/task-dangling-link/docs/adr/ADR-001-cart-totals-are-integer-cents.md` | project-owned (written here) | negative corpus `task-dangling-link` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-dangling-link/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T1-locked.md` | project-owned (written here) | negative corpus `task-dangling-link` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-dangling-link/go.mod` | project-owned (written here) | negative corpus `task-dangling-link` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-dangling-link/internal/cart/cart.go` | project-owned (written here) | negative corpus `task-dangling-link` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-dangling-link/internal/cart/cart_test.go` | project-owned (written here) | negative corpus `task-dangling-link` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-dangling-link/internal/money/doc.go` | project-owned (written here) | negative corpus `task-dangling-link` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-is-dir/docs/adr/ADR-001-cart-totals-are-integer-cents.md` | project-owned (written here) | negative corpus `task-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-is-dir/docs/adr/ADR-001-cart-totals-are-integer-cents/tasks/T1-locked.md/keep` | project-owned (written here) | negative corpus `task-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-is-dir/go.mod` | project-owned (written here) | negative corpus `task-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-is-dir/internal/cart/cart.go` | project-owned (written here) | negative corpus `task-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-is-dir/internal/cart/cart_test.go` | project-owned (written here) | negative corpus `task-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/task-is-dir/internal/money/doc.go` | project-owned (written here) | negative corpus `task-is-dir` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/trailing-dot-names/docs/adr/004-T2-note.md.trailing-dot` | project-owned (written here) | negative corpus `trailing-dot-names` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain; tracked as `.trailing-dot` since a Windows checkout refuses a name ending in a dot: `docs/port/golden/compare.sh` makes the runtime name `004-T2-note.md.` |
| `docs/port/golden/negative/trailing-dot-names/docs/adr/2026-10-08-notes.md.trailing-dot` | project-owned (written here) | negative corpus `trailing-dot-names` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain; tracked as `.trailing-dot` since a Windows checkout refuses a name ending in a dot: `docs/port/golden/compare.sh` makes the runtime name `2026-10-08-notes.md.` |
| `docs/port/golden/negative/trailing-dot-names/docs/adr/ADR-001-a.md.trailing-dot` | project-owned (written here) | negative corpus `trailing-dot-names` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain; tracked as `.trailing-dot` since a Windows checkout refuses a name ending in a dot: `docs/port/golden/compare.sh` makes the runtime name `ADR-001-a.md.` |
| `docs/port/golden/negative/trailing-dot-names/docs/adr/ADR-003-c.md` | project-owned (written here) | negative corpus `trailing-dot-names` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/trailing-dot-names/docs/adr/ADR-003-c/tasks/README.md` | project-owned (written here) | negative corpus `trailing-dot-names` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/negative/trailing-dot-names/docs/adr/ADR-003-c/tasks/T1-a.md` | project-owned (written here) | negative corpus `trailing-dot-names` (a small invented repository that must fail) | hand-written; module `fixture`, invented cart domain |
| `docs/port/golden/out/qh/docs__adr__ADR-001-skills-are-never-linked.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-002-a-mutant-restore-outlives-its-process.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-003-a-gate-asserts-behaviour-not-shape.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-004-templates-are-not-linked.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-005-a-gate-reports-what-it-observed.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-006-a-verdict-that-names-its-own-reliability.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-007-a-dependency-that-crosses-records.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-008-the-plugin-is-not-the-repository.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-009-a-decision-names-what-enforces-it.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-010-a-claim-is-re-checked-or-it-is-not-counted.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-011-a-pointer-resolves-or-it-is-reported.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-012-the-gates-reach-a-client-with-no-shell.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-013-a-mutation-a-human-performed.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-014-a-task-that-is-honestly-unfinished.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-015-a-go-fence-can-reach-its-required-success.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-016-a-mutant-earns-its-verdict.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-017-a-permanent-fact-names-its-citation.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-018-every-ordered-step-names-its-proof.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-019-an-orphan-must-prove-it-is-ours.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-020-a-run-leaves-a-trace-outside-the-file.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-021-a-deleted-row-is-a-change-to-the-evidence.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-022-a-fence-names-what-its-claim-rests-on.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-023-a-measured-verdict-may-be-reused.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-024-a-state-the-vocabulary-cannot-express.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-025-a-clean-run-is-evidence-of-itself.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-026-the-front-door-is-a-product-page.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-027-the-harness-ships-an-operating-surface.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-028-a-step-names-the-run-that-exercised-it.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-029-a-role-declares-the-capability-it-needs.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-030-the-plugin-is-tested-as-installed.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-031-a-gate-answers-for-itself.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-032-an-eval-names-the-skill-it-exercises.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-033-prose-about-a-gate-is-checked-against-the-gate.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-034-a-corpus-root-is-a-question-not-an-empty-answer.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-035-a-confident-claim-is-checked-against-what-ran.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-036-the-asserted-arm-is-retired-and-the-rate-is-joined-to-evidence.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-037-advice-earns-its-place-by-being-acted-on.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-038-a-staged-product-not-a-funnel.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-039-records-use-the-same-listing.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-043-layer-from-stages-catalog.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-044-statusline-snippet-is-a-segment.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-045-one-record-grammar.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-049-an-unreadable-file-is-could-not-run.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-050-a-locked-test-body-is-not-rewritten.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-051-unproven-advise-does-not-invent-writes.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-052-an-explicit-relock-is-not-a-later-red.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-053-a-false-advisory-is-not-a-finding.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-054-a-go-raw-string-is-not-an-escape.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-055-an-escaped-quote-is-still-the-name.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-057-every-shipped-element-has-a-named-route.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-060-advisories-react-to-observed-events.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-061-an-unchecked-publish-is-refused.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-062-a-review-is-a-host-result.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-063-a-record-is-its-number-or-its-stem.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-064-corpus-chaos-is-the-release-loop.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-065-branch-state-serves-its-snapshot.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-066-git-refuses-an-unchecked-publish.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-067-the-publish-classifier-reads-the-command-as-the-shell-splits-it.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-068-git-refuses-in-a-linked-worktree-and-says-when-it-is-armed.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-069-a-stale-mutant-is-repointed-by-its-own-edit.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-070-a-peer-attestation-is-imported-and-checked-against-its-commit.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-071-a-rewritten-line-is-reanchored-on-the-text-around-its-edit.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-072-a-mutant-runs-only-the-tests-that-kill-it.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-073-a-narrowed-entry-runs-every-test-it-names.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-074-one-status-reading-and-one-record-definition.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-075-a-campaign-runs-in-a-worktree-and-says-its-load.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-076-a-recorded-mutant-runs-in-a-worktree.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-077-a-heavy-run-holds-a-lease-and-names-its-neighbours.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-078-a-lock-reads-javascript-as-javascript.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-079-every-gate-reads-javascript-one-way.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-080-no-hook-waits-on-the-artifact-pass.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-081-qh-check-reads-its-own-ledger.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-082-an-attestation-says-what-changed.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-083-the-lexer-reads-jsx.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-084-count-the-skills-adopters-use.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-085-a-build-diagnostic-in-an-assertion-is-a-kill.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-086-a-fresh-repository-commit-is-not-refused.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-087-measured-status-shapes-are-read.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-088-evidence-is-read-against-its-writer.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-089-the-probe-says-what-it-did-not-compare.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-090-a-quoted-message-is-data.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-091-the-catalogue-is-a-file-per-source.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-092-one-definition-of-a-record.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-093-a-literal-variable-directory-is-left-to-git.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-094-a-standing-fact-is-said-once-and-prose-reuses-the-pass.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-096-turn-end-findings-reach-the-agent.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-097-remove-what-nothing-acts-on.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-098-what-the-plugin-says-matches-what-it-does.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-099-sessionstart-does-not-list-ready-tasks.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-100-a-repeated-procedure-is-one-command.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-101-one-reader-per-check-ledger.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-102-a-syntax-finding-at-the-edit-reaches-the-agent.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-103-qh-check-points-at-a-faster-check.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-104-a-literal-path-commit-elsewhere.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-105-a-fast-committed-commit-is-checked-at-turn-end.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-106-a-paired-benchmark-says-what-the-plugin-buys.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-107-the-plugin-works-the-mrw-way.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-108-the-hooks-say-what-to-do-next.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-109-a-landed-plan-is-a-mutant-catalogue.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-110-a-static-core-owns-the-hooks.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-111-the-turn-end-judges-against-a-baseline.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-112-the-lifecycle-is-measured-where-it-can-work.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-113-the-go-core-takes-the-rules-and-side-doors-are-enumerated.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-114-the-core-serves-state-as-mcp-resources.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-115-a-release-judges-the-load-the-run-did-not-bring.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-116-qh-ships-as-release-assets-fetched-and-verified.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-117-the-evidence-is-written-only-by-its-tools.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-118-main-lands-only-a-sha-ci-passed.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-119-what-the-backlog-still-holds.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-120-nothing-left-out.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-121-a-watcher-that-steers-on-evidence.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-122-said-once-per-context.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-123-the-product-layer.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-124-skills-for-every-host.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-125-a-blocking-review-covers-nothing.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-126-one-run-per-release.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-127-an-escape-is-replayed-against-the-gates.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-128-say-less-and-measure-what-is-heard.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-129-a-test-lock-is-a-file-beside-its-row.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-130-checks-are-optional-tools.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-131-native-reader-identity-and-measured-cost.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-132-the-installed-plugin-includes-its-go-core.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-133-completion-claims-name-their-evidence.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-134-an-override-pass-names-its-test.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-135-branch-state-runs-in-the-core.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-136-the-edit-gates-run-from-the-core.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-137-the-decision-context-hook-runs-in-the-core.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-138-ci-runs-the-outside-run.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-139-the-landing-run-splits-its-longest-jobs.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-140-a-windows-gate-tree-ends-by-job.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-141-a-nested-corpus-is-read.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-142-a-byte-budget-for-the-reader.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-143-the-snapshot-is-written-under-a-lock.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-144-the-js-floor-merges-raw-coverage.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-145-adr-next-answers-a-batch.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-146-a-pin-landing-is-not-re-mutated.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/docs__adr__ADR-147-a-landing-no-release-can-rest-on-is-not-mutated.md.out` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/out/qh/index.tsv` | generated | Python adr-lint output for one record of this repository | `docs/port/golden/run.sh` over `docs/adr` |
| `docs/port/golden/run.sh` | project-owned (tooling) | golden script | part of this port |
| `go/checks/adr/testdata/fixtures.json.gz` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/checks/adr/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/checks/io/testdata/fixtures.json.gz` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it; recorded again in `af9b31c6` |
| `go/checks/io/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/checks/io/testdata/world.json.gz` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it; recorded again in `af9b31c6` |
| `go/checks/task/testdata/fixtures.json.gz` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/checks/task/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/checks/testdata/corpus.tar.gz` | generated (frozen copy) | the bytes of this repository's `docs/adr` records | every member path is in `git log --all --name-only -- docs/adr` |
| `go/checks/testdata/fixtures.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/checks/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/corpus/testdata/decode.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/corpus/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/grammar/rows/testdata/cases.json.gz` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/grammar/rows/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/grammar/testdata/core.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/grammar/testdata/corpus.tar.gz` | generated (frozen copy) | the bytes of this repository's `docs/adr` records | every member path is in `git log --all --name-only -- docs/adr` |
| `go/grammar/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/impact/testdata/jsrepo/docs/readme.md` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/lib/a.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/lib/b.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/lib/deep.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/lib/dyn.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/lib/orphan.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/plugin/bin/tool` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/plugin/scripts/dyn-literal.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/plugin/scripts/helper.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/plugin/scripts/parts.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/tests/a.test.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/tests/b.test.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/tests/c.test.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/tests/d.test.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/tests/e.test.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/jsrepo/tests/helpers/h.mjs` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/a/a.go` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/a/a_test.go` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/b/b.go` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/b/b_test.go` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/c/c.go` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/c/c_test.go` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/go.mod` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/web/app.js` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/web/app.test.js` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/impact/testdata/repo/web/other.js` | project-owned (written here) | a small invented repository for qh-impact (Go packages, ES modules) | hand-written; module `fixture` |
| `go/report/testdata/cases.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/report/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/testlookup/testdata/.gitattributes` | project-owned (tooling) | generator or attributes | part of this port |
| `go/testlookup/testdata/body/S.swift` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/T.php` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/a.mjs` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/adopt-wording.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adopt-wording.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-108.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-108.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-debt-archive.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-debt-archive.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-lint-caches.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-lint-caches.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-lint-mutant-lane.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-lint-mutant-lane.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-next-duplicates.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-next-duplicates.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-state-label.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-state-label.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/adr-verify-background.test.mjs` | project-owned (copy) | a real JavaScript test of this repository | copied by `gen_body.py` from `tests/adr-verify-background.test.mjs`; byte-equal: True |
| `go/testlookup/testdata/body/b.ts` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/c.tsx` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/crlf.mjs` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/d.mjs` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/e.js` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/go_00_hostile_test.go` | generated (gen_body.py copy) | the same input as `go/00_hostile_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/00_hostile_test.go`: True |
| `go/testlookup/testdata/body/go_01_one_subtest_test.go` | generated (gen_body.py copy) | the same input as `go/01_one_subtest_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/01_one_subtest_test.go`: True |
| `go/testlookup/testdata/body/go_02_range_subtest_test.go` | generated (gen_body.py copy) | the same input as `go/02_range_subtest_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/02_range_subtest_test.go`: True |
| `go/testlookup/testdata/body/go_03_internal_skip_test.go` | generated (gen_body.py copy) | the same input as `go/03_internal_skip_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/03_internal_skip_test.go`: True |
| `go/testlookup/testdata/body/go_04_helper_vectors_test.go` | generated (gen_body.py copy) | the same input as `go/04_helper_vectors_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/04_helper_vectors_test.go`: True |
| `go/testlookup/testdata/body/go_05_goroutine_select_test.go` | generated (gen_body.py copy) | the same input as `go/05_goroutine_select_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/05_goroutine_select_test.go`: True |
| `go/testlookup/testdata/body/go_06_benchmarks_test.go` | generated (gen_body.py copy) | the same input as `go/06_benchmarks_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/06_benchmarks_test.go`: True |
| `go/testlookup/testdata/body/go_07_raw_heavy_test.go` | generated (gen_body.py copy) | the same input as `go/07_raw_heavy_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/07_raw_heavy_test.go`: True |
| `go/testlookup/testdata/body/go_08_build_tag_no_tests_test.go` | generated (gen_body.py copy) | the same input as `go/08_build_tag_no_tests_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/08_build_tag_no_tests_test.go`: True |
| `go/testlookup/testdata/body/go_09_method_one_line_test.go` | generated (gen_body.py copy) | the same input as `go/09_method_one_line_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/09_method_one_line_test.go`: True |
| `go/testlookup/testdata/body/go_10_internal_helper_test.go` | generated (gen_body.py copy) | the same input as `go/10_internal_helper_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/10_internal_helper_test.go`: True |
| `go/testlookup/testdata/body/go_11_tempdir_variadic_test.go` | generated (gen_body.py copy) | the same input as `go/11_tempdir_variadic_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/11_tempdir_variadic_test.go`: True |
| `go/testlookup/testdata/body/go_12_testmain_methods_test.go` | generated (gen_body.py copy) | the same input as `go/12_testmain_methods_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/12_testmain_methods_test.go`: True |
| `go/testlookup/testdata/body/go_13_custom_tag_test.go` | generated (gen_body.py copy) | the same input as `go/13_custom_tag_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/13_custom_tag_test.go`: True |
| `go/testlookup/testdata/body/go_14_long_names_test.go` | generated (gen_body.py copy) | the same input as `go/14_long_names_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/14_long_names_test.go`: True |
| `go/testlookup/testdata/body/go_15_cleanup_closure_test.go` | generated (gen_body.py copy) | the same input as `go/15_cleanup_closure_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/15_cleanup_closure_test.go`: True |
| `go/testlookup/testdata/body/go_16_closure_helper_test.go` | generated (gen_body.py copy) | the same input as `go/16_closure_helper_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/16_closure_helper_test.go`: True |
| `go/testlookup/testdata/body/go_17_fake_methods_test.go` | generated (gen_body.py copy) | the same input as `go/17_fake_methods_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/17_fake_methods_test.go`: True |
| `go/testlookup/testdata/body/go_18_receiver_helpers_test.go` | generated (gen_body.py copy) | the same input as `go/18_receiver_helpers_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/18_receiver_helpers_test.go`: True |
| `go/testlookup/testdata/body/go_19_raw_json_test.go` | generated (gen_body.py copy) | the same input as `go/19_raw_json_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/19_raw_json_test.go`: True |
| `go/testlookup/testdata/body/go_20_golden_format_test.go` | generated (gen_body.py copy) | the same input as `go/20_golden_format_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/20_golden_format_test.go`: True |
| `go/testlookup/testdata/body/go_21_nested_range_test.go` | generated (gen_body.py copy) | the same input as `go/21_nested_range_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/21_nested_range_test.go`: True |
| `go/testlookup/testdata/body/go_22_plain_internal_test.go` | generated (gen_body.py copy) | the same input as `go/22_plain_internal_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/22_plain_internal_test.go`: True |
| `go/testlookup/testdata/body/go_23_small_helper_test.go` | generated (gen_body.py copy) | the same input as `go/23_small_helper_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/23_small_helper_test.go`: True |
| `go/testlookup/testdata/body/go_24_nested_subtests_test.go` | generated (gen_body.py copy) | the same input as `go/24_nested_subtests_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/24_nested_subtests_test.go`: True |
| `go/testlookup/testdata/body/go_25_one_line_tests_test.go` | generated (gen_body.py copy) | the same input as `go/25_one_line_tests_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/25_one_line_tests_test.go`: True |
| `go/testlookup/testdata/body/go_26_variadic_helper_test.go` | generated (gen_body.py copy) | the same input as `go/26_variadic_helper_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/26_variadic_helper_test.go`: True |
| `go/testlookup/testdata/body/go_x1_vectors_test.go` | generated (gen_body.py copy) | the same input as `go/x1_vectors_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/x1_vectors_test.go`: True |
| `go/testlookup/testdata/body/go_x2_table_subtests_test.go` | generated (gen_body.py copy) | the same input as `go/x2_table_subtests_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/x2_table_subtests_test.go`: True |
| `go/testlookup/testdata/body/go_x3_table_run_test.go` | generated (gen_body.py copy) | the same input as `go/x3_table_run_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/x3_table_run_test.go`: True |
| `go/testlookup/testdata/body/go_x4_map_param_test.go` | generated (gen_body.py copy) | the same input as `go/x4_map_param_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/x4_map_param_test.go`: True |
| `go/testlookup/testdata/body/go_x5_import_scan_test.go` | generated (gen_body.py copy) | the same input as `go/x5_import_scan_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/x5_import_scan_test.go`: True |
| `go/testlookup/testdata/body/go_x6_external_import_test.go` | generated (gen_body.py copy) | the same input as `go/x6_external_import_test.go`, read by the body readers | copied by `gen_body.py`; byte-equal to `go/x6_external_import_test.go`: True |
| `go/testlookup/testdata/body/lib.rs` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/p_test.go` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/py_00_selftest_fixture.py` | generated (gen_body.py copy) | the same input as `py/00_selftest_fixture.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/00_selftest_fixture.py`: True |
| `go/testlookup/testdata/body/py_01_test_duration.py` | generated (gen_body.py copy) | the same input as `py/01_test_duration.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/01_test_duration.py`: True |
| `go/testlookup/testdata/body/py_02_class_param_tmp.py` | generated (gen_body.py copy) | the same input as `py/02_class_param_tmp.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/02_class_param_tmp.py`: True |
| `go/testlookup/testdata/body/py_03_classes_with_blocks.py` | generated (gen_body.py copy) | the same input as `py/03_classes_with_blocks.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/03_classes_with_blocks.py`: True |
| `go/testlookup/testdata/body/py_04_monkeypatch_classes.py` | generated (gen_body.py copy) | the same input as `py/04_monkeypatch_classes.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/04_monkeypatch_classes.py`: True |
| `go/testlookup/testdata/body/py_05_fstring_heavy.py` | generated (gen_body.py copy) | the same input as `py/05_fstring_heavy.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/05_fstring_heavy.py`: True |
| `go/testlookup/testdata/body/py_06_many_top_tests_raises.py` | generated (gen_body.py copy) | the same input as `py/06_many_top_tests_raises.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/06_many_top_tests_raises.py`: True |
| `go/testlookup/testdata/body/py_07_mock_decorators_unicode.py` | generated (gen_body.py copy) | the same input as `py/07_mock_decorators_unicode.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/07_mock_decorators_unicode.py`: True |
| `go/testlookup/testdata/body/py_08_tmp_path_tests.py` | generated (gen_body.py copy) | the same input as `py/08_tmp_path_tests.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/08_tmp_path_tests.py`: True |
| `go/testlookup/testdata/body/py_09_long_docstrings.py` | generated (gen_body.py copy) | the same input as `py/09_long_docstrings.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/09_long_docstrings.py`: True |
| `go/testlookup/testdata/body/py_10_three_test_classes.py` | generated (gen_body.py copy) | the same input as `py/10_three_test_classes.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/10_three_test_classes.py`: True |
| `go/testlookup/testdata/body/py_11_eight_small_classes.py` | generated (gen_body.py copy) | the same input as `py/11_eight_small_classes.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/11_eight_small_classes.py`: True |
| `go/testlookup/testdata/body/py_12_yield_fixture_unicode.py` | generated (gen_body.py copy) | the same input as `py/12_yield_fixture_unicode.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/12_yield_fixture_unicode.py`: True |
| `go/testlookup/testdata/body/py_13_two_helpers.py` | generated (gen_body.py copy) | the same input as `py/13_two_helpers.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/13_two_helpers.py`: True |
| `go/testlookup/testdata/body/py_14_unicode_literals.py` | generated (gen_body.py copy) | the same input as `py/14_unicode_literals.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/14_unicode_literals.py`: True |
| `go/testlookup/testdata/body/py_15_with_heavy_mock.py` | generated (gen_body.py copy) | the same input as `py/15_with_heavy_mock.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/15_with_heavy_mock.py`: True |
| `go/testlookup/testdata/body/py_16_classes_unicode.py` | generated (gen_body.py copy) | the same input as `py/16_classes_unicode.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/16_classes_unicode.py`: True |
| `go/testlookup/testdata/body/py_17_fstring_unicode_semicolon.py` | generated (gen_body.py copy) | the same input as `py/17_fstring_unicode_semicolon.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/17_fstring_unicode_semicolon.py`: True |
| `go/testlookup/testdata/body/py_18_small_raises_mock.py` | generated (gen_body.py copy) | the same input as `py/18_small_raises_mock.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/18_small_raises_mock.py`: True |
| `go/testlookup/testdata/body/py_19_seven_classes.py` | generated (gen_body.py copy) | the same input as `py/19_seven_classes.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/19_seven_classes.py`: True |
| `go/testlookup/testdata/body/py_20_docstring_fstring.py` | generated (gen_body.py copy) | the same input as `py/20_docstring_fstring.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/20_docstring_fstring.py`: True |
| `go/testlookup/testdata/body/py_21_nested_def_in_method.py` | generated (gen_body.py copy) | the same input as `py/21_nested_def_in_method.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/21_nested_def_in_method.py`: True |
| `go/testlookup/testdata/body/py_22_many_tests_unicode_mock.py` | generated (gen_body.py copy) | the same input as `py/22_many_tests_unicode_mock.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/22_many_tests_unicode_mock.py`: True |
| `go/testlookup/testdata/body/py_23_multiline_signature_if.py` | generated (gen_body.py copy) | the same input as `py/23_multiline_signature_if.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/23_multiline_signature_if.py`: True |
| `go/testlookup/testdata/body/py_24_patch_decorators_unicode.py` | generated (gen_body.py copy) | the same input as `py/24_patch_decorators_unicode.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/24_patch_decorators_unicode.py`: True |
| `go/testlookup/testdata/body/py_25_class_docstrings.py` | generated (gen_body.py copy) | the same input as `py/25_class_docstrings.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/25_class_docstrings.py`: True |
| `go/testlookup/testdata/body/py_90_hostile.py` | generated (gen_body.py copy) | the same input as `py/90_hostile.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/90_hostile.py`: True |
| `go/testlookup/testdata/body/py_91_splitlines.py` | generated (gen_body.py copy) | the same input as `py/91_splitlines.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/91_splitlines.py`: True |
| `go/testlookup/testdata/body/py_92_crlf.py` | generated (gen_body.py copy) | the same input as `py/92_crlf.py`, read by the body readers | copied by `gen_body.py`; byte-equal to `py/92_crlf.py`: True |
| `go/testlookup/testdata/body/s_test.sh` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body/t_test.py` | generated (gen_body.py) | hostile input for one language's body reader | written from the `HOSTILE` table (or the CRLF literal) of `gen_body.py` |
| `go/testlookup/testdata/body_fixtures.json` | generated | the Python reference's answers over the inputs above | `python3 -I go/testlookup/testdata/gen.py` / `gen_body.py` |
| `go/testlookup/testdata/fixtures.json` | generated | the Python reference's answers over the inputs above | `python3 -I go/testlookup/testdata/gen.py` / `gen_body.py` |
| `go/testlookup/testdata/gen.py` | project-owned (tooling) | generator or attributes | part of this port |
| `go/testlookup/testdata/gen_body.py` | project-owned (tooling) | generator or attributes | part of this port |
| `go/testlookup/testdata/go/00_hostile_test.go` | project-owned (written here) | hostile Go: test names in comments, strings and raw strings; methods, generics, odd spacing | hand-written for the port; no other copy in history (`git log --all --find-object`) |
| `go/testlookup/testdata/go/01_one_subtest_test.go` | project-owned (written here) | external test package, helpers before tests, raw strings, one inline `t.Run` with an empty closure | created in `d34cb753`; replaces `go/01_*_test.go` |
| `go/testlookup/testdata/go/02_range_subtest_test.go` | project-owned (written here) | `t.Run(variable, ...)` inside a `range` loop (indented subtest), raw strings | created in `d34cb753`; replaces `go/02_*_test.go` |
| `go/testlookup/testdata/go/03_internal_skip_test.go` | project-owned (written here) | internal package, `range` over a map, `t.Skip`, a recursive non-test helper after the tests | created in `d34cb753`; replaces `go/03_*_test.go` |
| `go/testlookup/testdata/go/04_helper_vectors_test.go` | project-owned (written here) | `t.Helper` helper, raw strings concatenated with `+`, loop over cases | created in `d34cb753`; replaces `go/04_*_test.go` |
| `go/testlookup/testdata/go/05_goroutine_select_test.go` | project-owned (written here) | goroutine started in a test body, `select` with two cases, helper with `t.Helper` | created in `d34cb753`; replaces `go/05_*_test.go` |
| `go/testlookup/testdata/go/06_benchmarks_test.go` | project-owned (written here) | two one-line `Benchmark` functions with aligned braces, empty one-line tests, a test split over two lines with an empty body | created in `d34cb753`; replaces `go/06_*_test.go` |
| `go/testlookup/testdata/go/07_raw_heavy_test.go` | project-owned (written here) | many raw strings holding braces, quotes, `//` and a backslash; a raw string that spells a `func Test...` line | created in `d34cb753`; replaces `go/07_*_test.go` |
| `go/testlookup/testdata/go/08_build_tag_no_tests_test.go` | project-owned (written here) | `//go:build docker` file with no `Test` function: helpers only, struct tags in backticks, a multi-line raw constant | created in `d34cb753`; replaces `go/08_*_test.go` |
| `go/testlookup/testdata/go/09_method_one_line_test.go` | project-owned (written here) | a one-line method with `;` and `defer`, goroutines in a loop | created in `d34cb753`; replaces `go/09_*_test.go` |
| `go/testlookup/testdata/go/10_internal_helper_test.go` | project-owned (written here) | internal package, helpers before the tests, nested loop in a helper | created in `d34cb753`; replaces `go/10_*_test.go` |
| `go/testlookup/testdata/go/11_tempdir_variadic_test.go` | project-owned (written here) | helper with an inline interface parameter and a variadic, `t.TempDir` | created in `d34cb753`; replaces `go/11_*_test.go` |
| `go/testlookup/testdata/go/12_testmain_methods_test.go` | project-owned (written here) | `TestMain`, an interface and value-receiver methods taking `*testing.T` that are not tests, empty one-line tests | created in `d34cb753`; replaces `go/12_*_test.go` |
| `go/testlookup/testdata/go/13_custom_tag_test.go` | project-owned (written here) | a custom build tag (`integration`), one end-to-end test that builds a binary | created in `d34cb753`; replaces `go/13_*_test.go` |
| `go/testlookup/testdata/go/14_long_names_test.go` | project-owned (written here) | very long test names, `t.TempDir` twice | created in `d34cb753`; replaces `go/14_*_test.go` |
| `go/testlookup/testdata/go/15_cleanup_closure_test.go` | project-owned (written here) | build tag, one test, a `t.Cleanup` closure whose comment holds `}` and `{` | created in `d34cb753`; replaces `go/15_*_test.go` |
| `go/testlookup/testdata/go/16_closure_helper_test.go` | project-owned (written here) | a `func(t *testing.T)` closure passed to a helper, helpers between tests | created in `d34cb753`; replaces `go/16_*_test.go` |
| `go/testlookup/testdata/go/17_fake_methods_test.go` | project-owned (written here) | a fake with pointer-receiver methods (not tests), a variadic constructor, a goroutine with an argument | created in `d34cb753`; replaces `go/17_*_test.go` |
| `go/testlookup/testdata/go/18_receiver_helpers_test.go` | project-owned (written here) | helpers that are pointer-receiver methods taking `*testing.T`, multiple named results | created in `d34cb753`; replaces `go/18_*_test.go` |
| `go/testlookup/testdata/go/19_raw_json_test.go` | project-owned (written here) | a raw JSON literal per argument, raw strings holding a backslash pair | created in `d34cb753`; replaces `go/19_*_test.go` |
| `go/testlookup/testdata/go/20_golden_format_test.go` | project-owned (written here) | golden-file test with `t.Skip(err)`, `range` over a map | created in `d34cb753`; replaces `go/20_*_test.go` |
| `go/testlookup/testdata/go/21_nested_range_test.go` | project-owned (written here) | internal package, one test with three nested loops | created in `d34cb753`; replaces `go/21_*_test.go` |
| `go/testlookup/testdata/go/22_plain_internal_test.go` | project-owned (written here) | internal package, plain tests, no helpers | created in `d34cb753`; replaces `go/22_*_test.go` |
| `go/testlookup/testdata/go/23_small_helper_test.go` | project-owned (written here) | one small helper, three short tests | created in `d34cb753`; replaces `go/23_*_test.go` |
| `go/testlookup/testdata/go/24_nested_subtests_test.go` | project-owned (written here) | build tag, `TestMain`, a slice of fixtures, `t.Run(s.driver)` with seven literal `t.Run` nested inside, `t.Setenv`, value-receiver methods after the tests | created in `d34cb753`; replaces `go/24_*_test.go` |
| `go/testlookup/testdata/go/25_one_line_tests_test.go` | project-owned (written here) | seven empty one-line tests in a row, a one-line function with `;` at the end of the file | created in `d34cb753`; replaces `go/25_*_test.go` |
| `go/testlookup/testdata/go/26_variadic_helper_test.go` | project-owned (written here) | variadic helper, a composite literal in a `range` header, a one-line function at the end | created in `d34cb753`; replaces `go/26_*_test.go` |
| `go/testlookup/testdata/go/x1_vectors_test.go` | project-owned (written here) | internal package, test vectors read from files, two `range` loops | created in `d34cb753`; replaces `go/xframe_test.go` |
| `go/testlookup/testdata/go/x2_table_subtests_test.go` | project-owned (written here) | `[]struct` table tests with `t.Run(tt.name)`, a map ranged into `t.Run(name)`, `t.Cleanup` closures, many helpers, `defer`/`recover` | created in `d34cb753`; replaces `go/xserver_test.go` |
| `go/testlookup/testdata/go/x3_table_run_test.go` | project-owned (written here) | a `[]struct` table with `t.Run(c.name)`, `t.TempDir` | created in `d34cb753`; replaces `go/xstorage_test.go` |
| `go/testlookup/testdata/go/x4_map_param_test.go` | project-owned (written here) | a helper taking a map and returning two named results | created in `d34cb753`; replaces `go/xtesttimes_test.go` |
| `go/testlookup/testdata/go/x5_import_scan_test.go` | project-owned (written here) | a test that parses the package's own files, map literal in a `range` header | created in `d34cb753`; replaces `go/xtranslate_test.go` |
| `go/testlookup/testdata/go/x6_external_import_test.go` | project-owned (written here) | external test package importing a module path, a struct literal with a func field | created in `d34cb753`; replaces `go/xwildcard_test.go` |
| `go/testlookup/testdata/py/00_selftest_fixture.py` | project-owned (copy) | two plain top-level tests | same blob as `tests/fixtures/ok/test_selftest_fixture.py` (`git log --all --find-object`) |
| `go/testlookup/testdata/py/01_test_duration.py` | project-owned (copy) | a `unittest` class, a `with` block, a signature over two lines | same blob as `tests/fixtures/corpora/python-monorepo/services/api/test_duration.py` |
| `go/testlookup/testdata/py/02_class_param_tmp.py` | project-owned (written here) | class-level marker, `parametrize` on methods, a `def` nested in a method, `tmp_path` | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/02_*.py` |
| `go/testlookup/testdata/py/03_classes_with_blocks.py` | project-owned (written here) | five classes under markers, `with` blocks inside test bodies | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/03_*.py` |
| `go/testlookup/testdata/py/04_monkeypatch_classes.py` | project-owned (written here) | `monkeypatch` with a lambda, four marked classes, non-ASCII in a class docstring | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/04_*.py` |
| `go/testlookup/testdata/py/05_fstring_heavy.py` | project-owned (written here) | f-strings in asserts and messages, `{{` escapes, `!r`, `=` specifier | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/05_*.py` |
| `go/testlookup/testdata/py/06_many_top_tests_raises.py` | project-owned (written here) | a helper class that is not a test class, many top-level tests, `pytest.raises` in `with`, non-ASCII keys and emoji | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/06_*.py` |
| `go/testlookup/testdata/py/07_mock_decorators_unicode.py` | project-owned (written here) | stacked `@patch` decorators (one to three) on top-level tests, `@patch.dict`, a lambda, box-drawing output | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/07_*.py` |
| `go/testlookup/testdata/py/08_tmp_path_tests.py` | project-owned (written here) | ten top-level tests each writing under `tmp_path`, escaped quotes in a string | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/08_*.py` |
| `go/testlookup/testdata/py/09_long_docstrings.py` | project-owned (written here) | long docstrings, one holding a `def test_...` line; single-quoted docstring; two context managers in one `with` | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/09_*.py` |
| `go/testlookup/testdata/py/10_three_test_classes.py` | project-owned (written here) | three test classes with five short methods each | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/10_*.py` |
| `go/testlookup/testdata/py/11_eight_small_classes.py` | project-owned (written here) | eight small test classes | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/11_*.py` |
| `go/testlookup/testdata/py/12_yield_fixture_unicode.py` | project-owned (written here) | `@pytest.fixture` with `yield`, a `@contextlib.contextmanager` helper, names in Lithuanian, Japanese, Greek, Cyrillic and Arabic | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/12_*.py` |
| `go/testlookup/testdata/py/13_two_helpers.py` | project-owned (written here) | two helpers at the top, four tests, `with` blocks | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/13_*.py` |
| `go/testlookup/testdata/py/14_unicode_literals.py` | project-owned (written here) | short tests whose literals are almost all non-ASCII (many scripts, combining marks, emoji) | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/14_*.py` |
| `go/testlookup/testdata/py/15_with_heavy_mock.py` | project-owned (written here) | nested `with mock.patch(...)` up to three levels, a lambda side effect, `pytest.raises` | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/15_*.py` |
| `go/testlookup/testdata/py/16_classes_unicode.py` | project-owned (written here) | two classes whose methods hold non-ASCII queries, lambdas as sort keys | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/16_*.py` |
| `go/testlookup/testdata/py/17_fstring_unicode_semicolon.py` | project-owned (written here) | f-strings with non-ASCII and nested quotes, a line ending in `;`, a multi-line f-string in parentheses | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/17_*.py` |
| `go/testlookup/testdata/py/18_small_raises_mock.py` | project-owned (written here) | four small tests with `pytest.raises` and `mock.patch` | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/18_*.py` |
| `go/testlookup/testdata/py/19_seven_classes.py` | project-owned (written here) | a non-test class with methods, then seven test classes with three methods each | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/19_*.py` |
| `go/testlookup/testdata/py/20_docstring_fstring.py` | project-owned (written here) | long docstrings holding braces, f-strings, `try`/`finally` in a test | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/20_*.py` |
| `go/testlookup/testdata/py/21_nested_def_in_method.py` | project-owned (written here) | a `def` nested in a method with its own docstring, `mock.mock_open` | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/21_*.py` |
| `go/testlookup/testdata/py/22_many_tests_unicode_mock.py` | project-owned (written here) | many short tests with `mock.patch` around `input`, non-ASCII prompts and answers | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/22_*.py` |
| `go/testlookup/testdata/py/23_multiline_signature_if.py` | project-owned (written here) | method signatures over several lines ending in `):`, a top-level `try`/`except` block, `monkeypatch` | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/23_*.py` |
| `go/testlookup/testdata/py/24_patch_decorators_unicode.py` | project-owned (written here) | `@patch` stacks with keyword arguments (`create=True`), `@patch.object`, non-ASCII messages | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/24_*.py` |
| `go/testlookup/testdata/py/25_class_docstrings.py` | project-owned (written here) | one class, two methods, docstrings at class and method level | created in `d34cb753`, text revised in `d3cb17b6`; replaces `py/25_*.py` |
| `go/testlookup/testdata/py/90_hostile.py` | project-owned (written here) | hostile Python: defs in if/try/for/with/match, nested defs, decorators over lines, async | hand-written for the port |
| `go/testlookup/testdata/py/91_splitlines.py` | generated (gen.py) | form feed / CRLF and lone CR line ends | written by `write_hostile_python` in `gen.py` |
| `go/testlookup/testdata/py/92_crlf.py` | generated (gen.py) | form feed / CRLF and lone CR line ends | written by `write_hostile_python` in `gen.py` |
| `go/textx/testdata/classes.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/textx/testdata/clipped.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/textx/testdata/codepoints.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/textx/testdata/gen.py` | project-owned (tooling) | generator | part of this port |
| `go/textx/testdata/lines.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/textx/testdata/strip.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
| `go/textx/testdata/visible.json` | generated | the Python reference's answers (this repository's records or literals in `gen.py`) | `gen.py` beside it |
