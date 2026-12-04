# Agent instructions

**Read [`CLAUDE.md`](CLAUDE.md) in this directory before changing anything.** It is the rulebook
for this repository, and the evidence behind each rule is in `.claude/rules/`, one file per section.
This file exists because Codex and other harnesses look for `AGENTS.md`; a second full copy would be
the two-copies-drift failure this project has accepted decisions about (ADR-001, ADR-004).

The rules whose cost of missing is not a wasted hour are repeated here:

- **`plugin/` is the marketplace package; native binaries arrive as verified release assets (ADR-116). Sources above it produce the release and never ship.**
  In the tests, `repoRoot` is the repository and `root` is the plugin — different directories.
- **Never commit while a gate is red, and never pipe or filter a gate.** Ordinary commits need `bash scripts/selftest.sh` green after the last edit.
  For a release candidate, run the fast check before commit and the full selftest on that commit before push (`CLAUDE.md` §13). `| tail` and `|| true` hide the exit code; `grep -v advice` hides the findings. Never chain a commit after a
  test in one command; `qh-check --commit -F -` is the one sanctioned pair (it commits only on the check's pass).
- **Call a gate by its working-tree path, never its bare name.** `adr-lint` on `PATH` runs an
  installed release, not your edit. Use `python3 plugin/bin/adr-lint`, `node plugin/scripts/…`.
- **Nothing personal reaches GitHub.** Public repository; it publishes its own corpus. Never write
  an absolute home path anywhere tracked. `git status --short` before every push, and read it.
- **Paths are where platforms break.** CI blocks on Windows, macOS and Linux. Normalize both
  separators before any structural test on a path; never write a separator into a literal you will
  compare; any file matched across a line boundary needs `text eol=lf`, asserted via
  `git check-attr`; make the platform a parameter. You cannot run Windows locally.
- **Evidence is tool-written.** `## Verification Log` and `## Mutation Log` are written by
  `adr-verify`, never by hand. A GREEN mutation is a finding about the test.
- **A gate never reports an observation it did not make.** Could-not-look is its own word, never a
  verdict.
- **A classifier is an empirical claim.** A predicate over shell commands, runner names or paths is
  not code you can reason correct: execute each name before writing it down, on the case the gate is
  actually about, and reproduce shell semantics against a shell. "Not recognised as X" is never
  "known to be not-X" — that is the direction that fails open.
- **No counts in the instruction files.** Run something if you want to know how many.
- **Read and edit through `mrw`, not `sed`/`head`/`awk`/heredocs.** It refuses a write to lines it
  has not served you and reports a verdict for every hunk; a refusal is the tool working.
- **Remember through the team-memory MCP this machine's instructions name** (memoryd on the owner's Mac; the palace,
  `am_*`, where that is what the machine runs): recall before touching unfamiliar code; write what you learned and where
  you stopped before you stop. This project's space for what holds here; a craft space for what holds anywhere.
- **`main` moves through `node scripts/land.mjs`** (ADR-118), as this repository's policy. The forge's ruleset refuses a
  push to main whose sha lacks the required checks; `land.mjs` gets them by running CI on `land/<sha>` first, then
  fast-forwards main. A release lands through `scripts/release.mjs`, which uses it.
- **Always-on unread is actioned.** Advice, an unchanged brief, invented Stop paths, an inferred check called the project's own — classify and act (`CLAUDE.md` §17).

Everything else — and the measurements behind all of the above — is in `CLAUDE.md` and
`.claude/rules/`.
