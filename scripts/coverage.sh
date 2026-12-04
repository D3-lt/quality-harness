#!/usr/bin/env bash
# coverage.sh — measure this project's own test coverage and hold a floor.
#
# Two surfaces, measured separately because they are executed differently:
#   * the JavaScript hooks, measured by node's own coverage over tests/*.test.mjs
#   * the Python gates in bin/, which the same suite drives as SUBPROCESSES, so
#     they need coverage.py started inside each child (COVERAGE_PROCESS_START).
#
# The floors are a ratchet, not a target: they sit just under the measured value
# so a regression fails and an improvement is free. Raise them when the measured
# number moves up for good. `--report` prints the numbers without enforcing.
#
# Exit: 0 = every measured surface is at or above its floor
#       1 = a floor was breached, or a required measurement could not run
set -euo pipefail

REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
# ADR-008: the tests are the repository's, the measured surface is the plugin's.
ROOT="$REPO/plugin"
# ADR-126 T2: one surface per CI job, so the two passes of the suite run in parallel rather than in series (53 min, 2026-10-22).
# Neither floor moves; with no surface named, both are measured, as before.
MODE=
SURFACE=both
SELFTEST=0
for arg in "$@"; do
  case "$arg" in
    --report) MODE=--report ;;
    --js) SURFACE=js ;;
    --python) SURFACE=python ;;
    --python-selftest) SURFACE=python; SELFTEST=1 ;;
    *) printf 'usage: coverage.sh [--report] [--js | --python | --python-selftest]\n' >&2; exit 2 ;;
  esac
done
# ADR-126 T3: the suite's own observe budget, as scripts/selftest.sh sets it (CLAUDE.md §7).
export QUALITY_HARNESS_OBSERVE_BUDGET_MS=60000

# Floors. Measured 2026-08-25 (Wave 3): js 94.92 line / 85.43 branch / 95.59 funcs,
# python 83%. Every gate in bin/ is now at or above 69%; the whole surface was at
# 63% before the plan's waves, with adr-verify — the anti-fabrication tool — the
# least covered file in the repository at 47%. The JS branch figure sits close to
# its floor on purpose: it is held, not padded.
JS_LINES=${QUALITY_HARNESS_JS_LINES:-94}
# 84, not 85, and the difference is a correction rather than a concession.
# The 85 was calibrated while measurement was NOISY-HIGH: parallel runs sometimes
# double-counted in-process paths and reported up to 97.00 lines / 85.43 branches
# on a tree that serially measures 94.85 / 85.31. Once --test-concurrency=1 made
# the numbers honest, branches settled at 85.09-85.42 locally and 84.97 on CI —
# straddling a floor derived from the inflated regime, which is why CI failed on
# a tree nobody had regressed.
#
# Lines and functions are UNCHANGED: they hold their floors with room to spare.
# Only branches were calibrated against noise, and only branches move.
#
# This is not "lower it until it passes". The gap is named and owned:
# scripts/sync-standalone.mjs 72.73, scripts/work-next.mjs 74.58,
# scripts/adr-state.mjs 80.85 — raising those raises this back, and BACKLOG §34
# carries the work. Raise this number when they do; do not raise it by hand.
JS_BRANCHES=${QUALITY_HARNESS_JS_BRANCHES:-84}
JS_FUNCTIONS=${QUALITY_HARNESS_JS_FUNCTIONS:-95}
PY_TOTAL=${QUALITY_HARNESS_PY_TOTAL:-82}

# A measurement that cannot run is not a pass. Locally a missing coverage.py is
# reported and skipped; CI sets this so the same absence fails the build.
STRICT=${QUALITY_HARNESS_COVERAGE_STRICT:-0}

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# CLI compatibility tests use this checkout's core, shared by the coverage workers.
if [ "$SELFTEST" = 0 ]; then
  QUALITY_HARNESS_QH_BIN="$WORK/qh"
  case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) QUALITY_HARNESS_QH_BIN="$QUALITY_HARNESS_QH_BIN.exe" ;; esac
  node "$REPO/scripts/build-core.mjs" --native "$QUALITY_HARNESS_QH_BIN"
  case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) QUALITY_HARNESS_QH_BIN=$(cygpath -w "$QUALITY_HARNESS_QH_BIN") ;; esac
  export QUALITY_HARNESS_QH_BIN
fi
# The floor measures the PLUGIN, not the tools that test it. mutate.mjs is a test
# runner: it rewrites source and restores it, so importing it to exercise its
# functions would run a mutation campaign inside the coverage run. Its own guards
# are asserted through its CLI in tests/gate-rules.test.mjs, which is a
# subprocess and therefore invisible to --experimental-test-coverage. Excluding
# it is honest; letting it drag the floor down until someone lowers the floor is
# not, because the floor is what protects everything else.
# Both excludes, not one: passing --test-coverage-exclude REPLACES node's default,
# which is what keeps the test files themselves out of the report. Excluding only
# mutate.mjs pulled every tests/*.mjs in at ~100% and lifted "all files" from
# 93.6% to 97.9% — a floor that measures its own tests measures nothing.
js_flags=(--test-coverage-exclude='**/tests/**' --test-coverage-exclude='scripts/mutate.mjs')
if [ "$MODE" != "--report" ]; then
  js_flags+=(
    "--test-coverage-lines=$JS_LINES"
    "--test-coverage-branches=$JS_BRANCHES"
    "--test-coverage-functions=$JS_FUNCTIONS"
  )
fi

if [ "$SURFACE" != python ]; then
printf '== JavaScript hooks ==\n'
# ${a[@]+"${a[@]}"} — not "${a[@]}". Under `set -u`, bash 3.2 (still the system
# bash on macOS) treats an EMPTY array's expansion as an unbound variable and
# aborts. `--report` deliberately leaves js_flags empty, so the one mode that
# exists to read the numbers was the one mode that could not run there.
# --test-concurrency=1 is what makes this gate deterministic, and it is not a
# performance preference. `--experimental-test-coverage` measures only the parent
# process; NINE of fourteen test files here spawn subprocesses, so a line counts
# as covered when a test imports it and uncovered when a test spawns it. Run the
# files in parallel and which path wins varies per run.
#
# Measured 2026-08-27 on an unchanged tree. Parallel, ten runs: nine passed
# between 94.83 and 97.00 lines and ONE FAILED at 78.52 — a gate rejecting good
# code a tenth of the time, which teaches an agent that re-running is a valid
# response to red. Serial, ten runs: 94.83-94.85, spread 0.02, no failures.
# The cost is about 20s against 8s, which is nothing next to a flapping verdict.
node --test --test-concurrency=1 --experimental-test-coverage ${js_flags[@]+"${js_flags[@]}"} "$REPO"/tests/*.test.mjs \
  > "$WORK/js.log" 2>&1 || js_status=$?
js_status=${js_status:-0}
sed -n '/start of coverage report/,/end of coverage report/p' "$WORK/js.log" \
  | grep -Ev '^ℹ -+$' || true
if [ "$js_status" -ne 0 ]; then
  # `node --test` exits non-zero for a FAILING TEST and for a breached floor
  # alike, and this used to report both as the floor. On 2026-08-27 a forbidden
  # path in a new test comment was announced as "coverage is below the floor",
  # and the numbers printed above it were all above their floors — so the report
  # contradicted itself and the real failure was named nowhere. A gate that
  # misnames what broke sends people to fix the wrong thing.
  if grep -q '^✖ failing tests:' "$WORK/js.log"; then
    printf '\nFAIL — a JavaScript test failed, so coverage was not judged.\n'
    sed -n '/^✖ failing tests:/,$p' "$WORK/js.log" | head -40
    exit 1
  fi
  printf '\nFAIL — JavaScript coverage is below the floor (lines %s / branches %s / functions %s).\n' \
    "$JS_LINES" "$JS_BRANCHES" "$JS_FUNCTIONS"
  printf 'Add a test for the uncovered lines listed above, or lower the floor deliberately.\n'
  exit 1
fi
fi

if [ "$SURFACE" != js ]; then
printf '\n== Python gates (bin/) ==\n'
# The gates run as children of the JS suite, so coverage has to start itself
# inside every Python process the suite spawns rather than wrapping one command.
if ! python3 -c 'import inspect, coverage; assert "read_only" in inspect.signature(coverage.CoverageData.__init__).parameters' >/dev/null 2>&1; then
  printf 'SKIPPED — coverage.py 7.17.1 or later is not importable by python3 (its data files are read read-only).\n'
  printf '  Install it (pip install "coverage>=7.17.1") to measure the gates in bin/.\n'
  if [ "$STRICT" = "1" ] || [ "$SELFTEST" = 1 ]; then
    printf 'FAIL — QUALITY_HARNESS_COVERAGE_STRICT=1 and the gates could not be measured.\n'
    exit 1
  fi
  printf '\nPARTIAL — the Python gates were not measured.\n'
  exit 0
fi

mkdir -p "$WORK/hook"
cat > "$WORK/hook/sitecustomize.py" <<'PY'
# Started by every python3 the suite spawns, so a gate invoked as a subprocess
# is measured too. Silent on failure: a coverage hook must never break a gate.
try:
    import coverage
    coverage.process_startup()
except Exception:
    pass
PY
cat > "$WORK/coverage.cfg" <<CFG
[run]
branch = True
parallel = True
data_file = $WORK/.coverage
source =
    $ROOT/bin
    $ROOT/lib
CFG

if [ "$SELFTEST" = 1 ]; then
  # Only the test-runner children contribute. Other selftest gates would
  # inflate this comparison by measuring work outside the reference suite.
  QH_SUITE_COVERAGE_CONFIG="$WORK/coverage.cfg" QH_SUITE_COVERAGE_HOOK="$WORK/hook" bash "$REPO/scripts/selftest.sh"
else
(
  cd "$REPO"
  PYTHONPATH="$WORK/hook${PYTHONPATH:+:$PYTHONPATH}" \
  COVERAGE_PROCESS_START="$WORK/coverage.cfg" \
    node --test "$REPO"/tests/*.test.mjs > "$WORK/py-suite.log" 2>&1
) || {
  printf 'FAIL — the suite did not pass while measuring the gates.\n'
  # The whole failing-tests block, not a fixed tail: twenty lines cut a failing test's own output
  # off above its assertion, so a failure that appears only here could not be diagnosed from CI
  # (BACKLOG §324). The block is the reporter's last section, so from its header to the end.
  if grep -q '^✖ failing tests:' "$WORK/py-suite.log"; then
    sed -n '/^✖ failing tests:/,$p' "$WORK/py-suite.log" | head -400
  else
    tail -60 "$WORK/py-suite.log"
  fi
  exit 1
}
fi

# BACKLOG §461: every data file is read by coverage.py first (scripts/coverage-data-check.py). A file a killed process left with
# tables and no row recorded nothing and is left out, said; any other unreadable file fails here, named, instead of crashing the
# combine below, whose failure `|| true` used to hide until the report called it a low figure.
set -- "$WORK"/.coverage.*
if [ -e "$1" ] && ! python3 "$REPO/scripts/coverage-data-check.py" "$@"; then
  printf 'FAIL — coverage data the suite left could not be read, so the floor was not judged.\n'
  exit 1
fi
if ! combined=$(python3 -m coverage combine --rcfile="$WORK/coverage.cfg" 2>&1); then
  printf 'FAIL — coverage combine failed, so the floor was not judged:\n%s\n' "$combined"
  exit 1
fi
if [ -n "${QH_COVERAGE_JSON:-}" ]; then
  python3 -m coverage json --rcfile="$WORK/coverage.cfg" -o "$QH_COVERAGE_JSON"
fi
if [ "$MODE" = "--report" ]; then
  python3 -m coverage report --rcfile="$WORK/coverage.cfg" --sort=cover
  printf '\nREPORT — no floor enforced (--report).\n'
  exit 0
fi
if ! python3 -m coverage report --rcfile="$WORK/coverage.cfg" --sort=cover \
     --fail-under="$PY_TOTAL"; then
  printf '\nFAIL — Python gate coverage is below %s%%.\n' "$PY_TOTAL"
  printf 'Add a case to tests/gates.test.mjs or tests/gate-regressions.py.\n'
  exit 1
fi
fi

printf '\nPASS — coverage holds its floor on the %s surface(s) measured.\n' "$SURFACE"
