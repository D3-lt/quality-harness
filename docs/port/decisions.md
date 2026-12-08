# Decisions of the fork (dated, plain intent)
Up: `README.md`

- 2026-12-08: the goal is a Quality Harness that keeps quality and is fast: tests at the end of a task and once before merge,
  never a full suite per commit or per edit; fit for N agents working in parallel. Yardstick: `our-rules.md`.
- 2026-12-08: an earlier speed-up attempt (cache + process pool in Python) was not accepted upstream: not a source here.
- 2026-12-08: adr-lint moves to Go with records checked in parallel; proof = Go output equals Python output byte for byte over
  the golden corpora (`golden/`), the plugin root token masked; negative fixtures must fail the same way.
- 2026-12-08 (`proposal.md` section 8, all five accepted): one pre-merge gate script that the landing step calls; the
  coordinator writes the lane in line 1 of each task file (PoC is the default for a bug or a new mechanism); PoC work never
  reaches the gate; a hotfix writes a follow-up ledger row; the Haiku review panel belongs to the project, not the harness.
- 2026-12-08 (`00-index.md` section 7, all five accepted): no Python parser in Go (a def scanner by indentation); identical
  output bytes; the survival note kept with the same atomic write; an unexpected panic = exit 2 and a "could not run" line;
  Linux and macOS first, Windows later.
- 2026-12-08: a killed mutant is required only when a task changed non-test files; a pure test refactor proves itself by the
  same tests passing and relocked (`semantics.md`).
- 2026-12-08: in config, jq is the last step kind: a tool port first; jq only when no tool can say it now, or a stateless
  parser split over several hosts.
- 2026-12-08: a `debug` skill holds the red-first protocol (real failing input -> offline through the Ts -> red fixture of the
  first wrong T -> fix there -> class sweep); the other skills point to it.
- 2026-12-08: this fork's progress and decisions live in this tree (`open.md`, this file), not in another project's memory.
