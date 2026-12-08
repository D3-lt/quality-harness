# Dynamic drift check (go/drift/dynamic)

Up: `docs/port/00-index.md`. Package `dynamic`, called by `qh-drift dynamic`.

- Boundary: `Run(In{Files, Bound, Read}) (Out{Lines, Drifting}, error)`. Files = one `go test -json` output per host run of the same commit. `Read` nil = `os.ReadFile`; tests pass a fake. No clock, no sleep: pure over the parsed events.
- Key of a test = package + name (subtests included). Only `pass` and `fail` events with a `Test` count; `skip` and non-JSON build lines are ignored.
- Drifting when: (a) fails in some runs and passes in others (`<pkg> <Test>: fails on 1 of 3 runs (<files>)`); (b) max/min elapsed > Bound (default 3.0, strictly greater) and max >= 0.5 s (`<pkg> <Test>: 0.21 s .. 4.80 s across 3 runs (x22.9)`); min 0 gives ratio inf; (c) absent from some runs, one line (`<pkg> <Test>: absent from 1 of 3 runs (<files>)`).
- `Drifting` counts tests with at least one line; Lines are sorted by package, then name, then rule order.
- Gate hook: `plugin/scripts/pre-merge-gate.sh` runs on one host and collects no per-host test output, so nothing is added. The files come from the 3-host runner (a multi-host gate runner): each host's `go test -json` output, passed as `QH_DRIFT_FILES` when the gate is wired.
