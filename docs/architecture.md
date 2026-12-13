# Architecture: quality-harness

**Status:** Living — every ADR that changes structure updates this doc in the same commit.
**Repo:** this repository. `core/cmd/qh-stage` assembles the plugin from `plugin/` and the compiled Go core.
**Tier:** library
**Gate command:** `node --test tests/go-plugin.test.mjs tests/plugin-bundle.test.mjs tests/package.test.mjs tests/gates.test.mjs tests/workflows.test.mjs tests/hook-goldens.test.mjs tests/qh-core-parity.test.mjs tests/go-core-parity-adr-111.test.mjs tests/qh-check.test.mjs tests/ledger-writes.test.mjs tests/log-receipts.test.mjs tests/fail-open.test.mjs tests/publish-hook.test.mjs tests/observed-events.test.mjs tests/land.test.mjs tests/release.test.mjs tests/release-evidence.test.mjs tests/review-ledger.test.mjs tests/side-door-sweep.test.mjs tests/path-length.test.mjs`
**Last full audit:** 2026-10-20 — first authoring, derived from the tree at 522fce9f; no `/quality-harness:arch-write grill-only` run yet

This document describes the working tree. The records under `docs/adr/` describe
individual decisions. The implementation paths below reflect the Go migration.
Earlier records and their locked tests can still refer to the original Python
and Node programs used by the maintainer suite.

## Re-deriving this document

For the following commands, build a local plugin with `bash go/install.sh` and
put its generated `core/bin/plugin/bin` first on `PATH`.

| Question | Command |
|----------|---------|
| Which record governs which path, and where two records claim the same file | `qh adr-state` (`--json` for every path) |
| What governs a given path, and which tests catch it | `qh adr-context core/hooks/lifecycle.go` |
| Which task of a record is next, and what proves it | `adr-next docs/adr/ADR-110-a-static-core-owns-the-hooks.md` |
| Which commands the hooks register | `mrw read plugin/hooks/hooks.json` (`--grep '"command"' --count` for how many) |
| What each event is handed to | `mrw read --outline core/hooks/lifecycle.go` |
| Which file writes which ledger | `mrw read --grep '[a-z-]+\.jsonl' core/hooks core/internal` |
| What the forge requires before main moves | `mrw read .github/rulesets/main.json` |
| Whether this document still passes its own gate | `arch-lint docs/architecture.md` |

## Module Map

The last column names the decisions behind each behavior. Run `qh adr-state`
to see the paths governed by each record.

| Module | Layer | One reason to change | Owner |
|--------|-------|----------------------|-------|
| `plugin/.claude-plugin/plugin.json` | infra | the plugin's name, version and the components a host loads | ADR-008 |
| `plugin/hooks/hooks.json` | infra | which command each host event runs | ADR-038, ADR-060, ADR-110 T3 |
| `core/hooks/lifecycle.go` | api | reading, recording and delivering one native hook event | ADR-110, ADR-122 |
| `core/hooks/orientation.go` | domain | what a session is told when it starts | ADR-099 |
| `core/hooks/publish.go` | domain | what is said or refused before a tool runs | ADR-060, ADR-061, ADR-117 |
| `core/hooks/turnend.go` | domain | what a finished turn, subagent or task says about itself | ADR-060, ADR-096 |
| `core/hooks/sessionend.go` | domain | the row a session leaves for the next one | ADR-060 |
| `core/hooks/sessionend.go` | domain | the contract a spawned role is handed | ADR-060 |
| `core/hooks/publish.go` | domain | reviewer guards, commit tracking exports and reviewer state reports | ADR-060, ADR-128, ADR-130 |
| `core/hooks/publishcmd.go` | domain | which shell commands publish | ADR-067, ADR-090 |
| `core/hooks/shellwords.go` | domain | how shell text splits into words | ADR-067 |
| `core/hooks/shellgrammar.go` | domain | how the words of a check read as lists, pipelines, groups and definitions | ADR-120 |
| `core/hooks/ledger_guard.go` | domain | which writes into the state directory are refused | ADR-117 |
| `core/hooks/publish.go` | domain | what a read-only role may do | ADR-060 |
| `core/hooks/cli_publish.go` | adapter | recording the sha git committed for a session; retired publish events are no-ops | ADR-128, ADR-130 |
| `core/hooks/ledger.go` | domain | how the check ledgers are read | ADR-081, ADR-101 |
| `core/hooks/cli_check_record.go` | adapter | how a check run is written to the ledgers | ADR-060, ADR-111 |
| `core/hooks/cli_check.go` | api | running the project's check and recording it | ADR-060, ADR-081, ADR-100 |
| `core/hooks/eventlog.go` | adapter | where the state directory is and how the session log is appended | ADR-060 |
| `core/hooks/treefacts.go` | adapter | what git says about the working tree, bounded | ADR-060, ADR-068 |
| `core/hooks/artifact.go` | domain | the detached pass of record gates over what a session changed | ADR-080 |
| `core/hooks/shellhook_run.go` | adapter | bounded execution and output delivery for edit gates | ADR-038, ADR-080, ADR-136 |
| `core/hooks/cli_facts.go` | adapter | which record gate runs on an edited file | ADR-046, ADR-053 |
| `core/hooks/cli_edit.go` | adapter | per-edit syntax checks | ADR-038, ADR-119 |
| `core/hooks/branchstate_serve.go` | adapter | what CI says about the branch, from a snapshot | ADR-065 |
| `core/hooks/saidcontext.go` | domain | whether a hook item is already in the context it would be said into, from the last request the transcript records (Go twin: `core/hooks/saidcontext.go`) | ADR-122 |
| `core/hooks/cli_review.go` | adapter | launching a different-lineage review and recording it | ADR-062, ADR-100 |
| `core/hooks/decisioncorpus.go` | domain | how the record corpus is listed and what governs a path | ADR-039, ADR-063 |
| `core/hooks/decisioncorpus_read.go` | domain | decision context for the editor and CLI | ADR-137 |
| `core/hooks/cli_work.go` | domain | where a repository is in the lifecycle | ADR-038, ADR-043 |
| `core/hooks/cli_probe.go` | api | running every reader over a corpus this repository does not own | ADR-064, ADR-089 |
| `core/hooks/cli_status.go` | ui | the status-line segment | ADR-044 |
| `core/cmd/qh/commands.go` | api | dispatch of gates, tools and command versions | ADR-110 |
| `go/cli/lint/main.go` | domain | whether a record and its tasks are well formed and proved | ADR-045, ADR-117 |
| `core/internal/verify/main.go` | domain | running a task's Acceptance and writing its log rows | ADR-016, ADR-020, ADR-117 |
| `go/next/graph.go` | domain | which task is ready and what proves it | ADR-007, ADR-020 |
| `core/internal/gates/debt.go` | domain | deferred scope and open follow-ups across a corpus | ADR-014 |
| `core/internal/gates/judge.go` | domain | whether a record rests on anything observable | ADR-049 |
| `core/internal/gates/retire.go` | domain | an archive catalogue and its receipts | ADR-063 |
| `core/internal/gates/spec.go` | domain | a facts-first spec against its grammar and the code | ADR-079 |
| `core/internal/gates/arch.go` | domain | an architecture document against its template and the repository | ADR-045, ADR-049 |
| `core/internal/gates/postmortem.go` | domain | a postmortem against its schema | ADR-031 |
| `core/internal/mcp/server.go` | api | the reading gates over MCP stdio, for a client with no shell | ADR-012 |
| `core/hooks/cli_root.go` | infra | which installation the command selected | ADR-031 |
| `go/grammar/` | domain | the shared record and row grammar | ADR-045, ADR-092 |
| `core/hooks/verifyproc.go` | adapter | running a child bounded and killing its tree | ADR-045 |
| `plugin/skills/` | ui | what each lifecycle stage tells the agent to do | ADR-057 |
| `plugin/agents/` | ui | the spawned roles and the capability each declares | ADR-029, ADR-060 |
| `plugin/workflows/` | ui | the bounded multi-role workflows (consensus, review-ring, quality-cycle) | ADR-057, ADR-062 |
| `plugin/templates/` | domain | the shapes the gates read | ADR-009, ADR-017 |
| `plugin/scripts/qh-hook.sh` | adapter | selecting and verifying the bundled native hook binary | ADR-110, ADR-132 |
| `plugin/scripts/qh-fetch.sh` | infra | bounded native provisioning for source checkouts | ADR-116, ADR-132 |
| `plugin/scripts/core-assets.mjs` | domain | release asset names and platforms for the maintainer build | ADR-116 |
| `core/cmd/qh-stage/` | infra | runtime file selection, POSIX and Windows launchers and local installation | ADR-008, ADR-132 |
| `core/internal/standalone/` | infra | resolving installations, checking drift and managing standalone launchers | ADR-031 |
| `core/internal/syntax/` | adapter | syntax and workflow checks in the Go binary | ADR-102 |
| `core/hooks/cli_merge.go` | adapter | pre-merge gate and scratch worktree | ADR-080 |
| `core/hooks/cli_check_counter.go` | domain | interpreting project check summaries | ADR-081 |
| `core/cmd/qh/main.go` | api | the static binary's command line | ADR-110 |
| `core/hooks/` | domain | the authoritative native hook engine | ADR-110, ADR-113 |
| `scripts/` | infra | this repository's own tooling; never ships | ADR-008 |
| `tests/` | infra | this repository's suite and the mutation catalogue | ADR-003, ADR-091 |
| `.github/workflows/selftest.yml` | infra | what CI runs on main, on landings and on dispatch | ADR-023, ADR-118 |
| `.github/rulesets/main.json` | infra | what the forge requires before main moves | ADR-118 |
| `.github/rulesets/tags.json` | infra | the forge refuses an update or deletion of a `v*` tag; nothing compares it with the forge | ADR-147 |
| `.githooks/pre-commit` | infra | refusing a commit mid-mutation or of an unmutated shipped file | none by path in `adr-state`; BACKLOG §127c |

## Hook events

Every full-profile registration in `plugin/hooks/hooks.json` enters `plugin/scripts/qh-hook.sh`. It selects this platform's bundled native
binary only after its checksum verifies. Installed bundles never start an installer or fall back to a cache. A source
checkout can fetch its version through `qh-fetch.sh` on SessionStart or explicit `fetch`. Other events never install.
The [core profile](CORE-PROFILE.md) keeps the reviewer and ledger guards on PreToolUse.

| Event | Native entry | Implementation |
|-------|--------------|----------------|
| SessionStart | `qh hook SessionStart`; `qh bridge branch-state --cached 120` | Go orientation and Go branch state (ADR-135) |
| UserPromptSubmit | `qh bridge branch-state --brief --cached 120` | Go branch state, refreshed inline under a 2 s budget |
| SubagentStart | `qh hook SubagentStart` | `core/hooks/sessionend.go` contract |
| PreToolUse | `qh hook PreToolUse` | Go reviewer/evidence guards, decision context from the Go decision reader (ADR-137), artifact rules |
| PostToolUse | `qh bridge shell-hook --edit <facts> <syntax>` and `qh hook PostToolUse` | Go edit gates, output handling and write records |
| Stop, SubagentStop, TaskCompleted | `qh hook <event>` | Go descriptive evidence, reviewer state and artifact rules |
| PreCompact, SessionEnd | `qh hook <event>` | Go session state; SessionEnd stays in this process |

Reviewer-agent frontmatter selects `qh-hook reviewer-guard`; the global Go PreToolUse guard also enforces the role.

## The Go core

`core/cmd/qh/main.go` dispatches events and `commands.go` selects the gates,
CLI tools and MCP commands. `core/hooks/` records events and handles delivery,
suppression, guards, branch state and artifact passes. The shell hook bridge
runs both registered edit gates concurrently in one verified launch. Each
gate retains its own deadline. The write record has a separate hook.
The decision reader and CLI share status parsing in `go/grammar/rows`.
`core/internal/verify` and `core/internal/gates` use the shared Go grammar,
checks and test lookup packages under `go/`. The syntax checks use embedded
grammars and Go parsers. Project commands, task Acceptance fences, optional
PHP syntax checks and external reviewers still invoke their own tools.

`qh qh-mcp` serves the read-only, path-addressed tools. It validates parameters,
selects an allowed read operation, and launches the same executable with index
and diagnostic writes disabled. `qh mcp` serves repository resources separately.

`core/cmd/qh-stage` selects the runtime files and generates the gate launchers
for both installation paths. It binds the historical reviewer command in the
skill and workflow templates to `qh host-review`. Claude Code runs the workflow
files in its own host. The Node and Python implementations under `plugin/bin`,
`plugin/lib` and `plugin/scripts` stay in the checkout for the maintainer tests,
along with the reference hooks in `tests/helpers/node-hooks/`.

- `bash go/install.sh` builds the current platform's executable into a new local
  bundle with its checksum. It reads working files using Git's tracked paths.
- `scripts/build-core.mjs` builds the release targets declared in `core-assets.mjs`.
  CI uploads them and the source manifest as `qh-core-<attempt>`.
  `scripts/build-plugin.mjs` archives the committed plugin sources and checks
  the staging code against that revision. The maintainer ZIP builder adds the
  binaries, checksum files and source manifest under `native/`, preserves modes
  and verifies every entry. The ZIP and receipt form `qh-plugin-<attempt>`.

`release-assets.mjs` verifies both artifacts before `release.mjs` publishes them. `marketplace-source.mjs` verifies an
unauthenticated public download before producing a versioned archive URL and checksum. The catalogue pin lands separately,
after a cold install; it cannot be part of the archive's source commit because the archive includes that commit's identity.
Source-checkout caches remain under `CLAUDE_PLUGIN_DATA/qh/<version>/`, and the explicit `QUALITY_HARNESS_QH_BIN` seam remains
available to source checks. Neither path replaces a damaged installed bundle.

## The state directory

`stateDir` in `core/hooks/eventlog.go` is `<git-dir>/quality-harness/` for a
repository — a linked worktree's own git directory, so one worktree's checks never clear another's — and
`<tmpdir>/quality-harness/<sha256 of the directory>/` outside one. `QUALITY_HARNESS_STATE_DIR` replaces the root (each
repository keeps a hashed subdirectory under it); `corpus-probe` uses that to write nothing into a probed repository.

| File | Written by | Read by |
|------|------------|---------|
| `checks.jsonl` | explicit `qh-check` (`core/hooks/cli_check_record.go`), the only writer | runner reuse, descriptive turn-end claims, status and reports; never a publish prerequisite (ADR-130) |
| `fast-checks.jsonl` | `qh-check --fast` (`core/hooks/cli_check_record.go`) | `core/hooks/ledger.go`; no reader of a full pass opens it (ADR-081) |
| `baseline.jsonl` | explicit `qh-check --baseline` (`core/hooks/cli_check_record.go`); never SessionStart (ADR-130) | baseline reports and descriptive evidence readers |
| `skips.jsonl` | `qh-check` when it reuses a pass on the same tree (`core/hooks/cli_check_record.go`) | `qh ledger-report` |
| `passed-tests.json` | `qh-check`, after each pass: its test files by path and content, their test names where the runner was measured, and a full check's passed and skipped counts from its runners' summaries, per ledger and command (`core/hooks/cli_check_removed.go`) | `qh-check`'s next pass, which names a test file gone and not moved, a test gone from a file that stays, a test skipped in place, and a drop in the count no removal accounts for |
| `receipts.jsonl` | `adr-verify`, one row per log row it writes (`core/internal/verify/evidence.go`) | `adr-lint` (ADR-117 T2) |
| `reviews.jsonl` | `qh host-review`, one row per review it launched | `release-evidence.mjs` (ADR-100) |
| `sessions/<session>.jsonl` | every hook (`appendEvent`, `sessionLogFile`); check events imported from `checks.jsonl` | reviewer and artifact rules, descriptive evidence, `qh ledger-report`, commit tracking |

Beside it, under `CLAUDE_PLUGIN_DATA` (machine-local, not per repository): `claims.jsonl` (`core/hooks/notes.go` writes,
`qh claims-rate` reads) and `sessions.jsonl` (`core/hooks/sessionend.go` writes, `core/hooks/notes.go` reads).

ADR-117 makes the state directory written only by its tools: a hook-visible write into it is refused
(`core/hooks/ledger_guard.go`). Its refusal text names every writer: `qh-check` (checks, fast checks,
baseline, skips), `adr-verify` (receipts), the review launcher (`reviews.jsonl`) and the hooks (their session logs).

## The evidence chain

1. `adr-verify <task.md>` runs a task's `## Acceptance` fence (bounded by `core/hooks/verifyproc.go`) and appends the row to the
   task's `## Verification Log`; `--mutant` and `--mutant-plan` run a mutant in a worktree (ADR-076) and append to
   `## Mutation Log`; `--human` records a sign-off. Every row it writes leaves a receipt in `receipts.jsonl` (ADR-117 T2).
   Logs are never written by hand (CLAUDE.md §4).
2. `adr-lint <ADR.md>` reads the record and its tasks through `go/grammar/`, checks each row's digest against the
   Acceptance it claims, and refuses an uncommitted row no receipt names.
3. `adr-next` answers which task is ready and which carry exit-0 evidence for their current Acceptance; SessionStart and
   `qh work-next` read the same corpus listing (ADR-039).
4. The suite: `bash scripts/selftest.sh` is the project's declared `check` (`.quality-harness.json`), run through
   `qh-check`, which writes `checks.jsonl`; `fastCheck` is the per-commit subset (ADR-081, ADR-105).
5. The mutation campaign: `node scripts/mutate.mjs` runs `tests/mutations/<source>.json` (one file per mutated source,
   ADR-091) in a worktree of the working tree (ADR-075); CI shards it, and a pull-request or local run reuses a RED
   verdict whose mutated file and test files are unchanged (ADR-023; that key misses an input, docs/BACKLOG.md §476).
6. `node scripts/release-evidence.mjs <sha>` is the one answer to "may this sha be released": every job of the landing's
   full campaign concluded success (ADR-126), an outside run is filed for changed readers (`attest-import.mjs`, ADR-070), and a
   recorded review covers every plugin commit since the last tag (ADR-100). Its exit codes are in its own header.

## The release path

`node scripts/release.mjs` (ADR-100 T3) decides every step from what it observes, so a second run resumes:

1. A clean tree, the manifest version against the tags, a full `qh-check` on a machine not contended across it (ADR-115),
   and `bash scripts/dead-code-scan.sh`.
2. The landing, through `land` (`scripts/land.mjs`, ADR-118): it pushes the sha to `land/<sha>`; CI runs there
   (`.github/workflows/selftest.yml` runs on `land/**` pushes); once every context the forge requires has a successful
   newest check-run from the required app, it fast-forwards `main` to that same sha, reads the forge's `main` back and
   deletes `land/<sha>`. `.github/rulesets/main.json` (no bypass actors) refuses a push to `main` whose sha lacks the
   required checks; it does not require `land.mjs` itself, which is this repository's policy for getting them first.
3. The landing's own run on `land/<sha>` is the release run (ADR-126); only a forge that requires no check, and so leaves
   no landing run, gets the campaign dispatched on `main`.
4. It waits for every job of that run, bounded.
5. It runs `release-evidence` and acts only on its success.
6. It never dispatches while another dispatched run on the ref is in flight.
7. `git push origin <full sha>^{commit}:refs/tags/vX.Y.Z`, unforced, read back from the forge, then `gh release create vX.Y.Z --target <full sha> --latest --verify-tag` (ADR-147).

Exit codes for `release.mjs` and `land.mjs` are in each file's header.

## Sanctioned refusals

CLAUDE.md §3 sanctions the refusals it lists, and no others. Each lives in both implementations.

| Refusal | Record | Maintainer reference | Go | Opt-out |
|---------|--------|------|----|---------|
| A read-only role editing, committing or pushing | ADR-060 | `on-pre-tool-use.mjs` (`readOnlyVerdict`) | `core/hooks/publish.go` | none: it fences a role the caller made read-only |
| A hook-visible write into the state directory | ADR-117 | `ledger-guard.mjs` via `on-pre-tool-use.mjs` | `core/hooks/ledger_guard.go` | `"ledgers": "warn"` |

The opt-outs are keys in the project's `.quality-harness.json`. `.githooks/pre-commit` refuses too, but only in this
repository's own clones (it is not shipped): a commit while a mutation journal exists, and a staged shipped file nothing
mutates.

## Repository tooling

Repository sources do not ship. The release bundle contains the committed `plugin/` tree and verified native binaries built from `core/` (ADR-132).

- **The gate:** `scripts/selftest.sh`, which starts its test files through `scripts/run-tests.mjs` in the order
  `scripts/test-order.mjs` computes; `scripts/coverage.sh` holds the JavaScript and Python floors.
- **Mutation:** `scripts/mutate.mjs` and the catalogue under `tests/mutations/`, whose paths mirror the source each file
  mutates; `scripts/mutation-cache-merge.mjs` and `scripts/campaign-parity.mjs` serve CI's shards;
  `scripts/staged-mutation-guard.mjs` is what `.githooks/pre-commit` asks about an added shipped file;
  `scripts/test-locks.py` says which tasks lock a test (ADR-050).
- **Release:** `scripts/release.mjs`, `scripts/land.mjs`, `scripts/release-evidence.mjs`, `scripts/attest-import.mjs`.
- **Dead code and static checks:** `scripts/orphan-sweep.mjs`, `scripts/dead-code-scan.sh` (with
  `scripts/vulture-allowlist.py`), `scripts/unused-names.sh`.
- **Sweeps** (advisory, a place to look): `scripts/flag-claim-sweep.mjs`, `scripts/backlog-claim-sweep.mjs`,
  `scripts/backlog-record-sweep.mjs`, `scripts/chaos-fixture-sweep.mjs`, `scripts/untimed-spawns.mjs`,
  `scripts/untimed-children.py`, and `scripts/side-door-sweep.mjs` over `scripts/side-doors.json` (ADR-113 T3, ADR-117).
- **Component declarations:** `scripts/components.json`, held to the tree by `scripts/component-manifest.mjs`: every file
  under `plugin/` and every `hooks.json` entry names what consumes it.
- **Hooks for this clone:** `git config core.hooksPath .githooks` (CLAUDE.md §2).

## Dependency Contracts

| # | Rule | Check |
|---|------|-------|
| D1 | The archive contains the staged plugin and verified native assets (ADR-008, ADR-132) | `node --test tests/go-plugin.test.mjs tests/plugin-bundle.test.mjs tests/bundled-core.test.mjs` |
| D2 | Every historical Python gate loads the record grammar from the `plugin/lib/record.py` beside its own `bin/`, and none keeps a copy (ADR-045) | `node --test tests/gates.test.mjs` |
| D3 | Every spawned role declares the capability it needs (ADR-029) | `node --test tests/workflows.test.mjs` |
| D4 | `qh hook` answers what the test-only Node oracle answers, row for row, for the same payloads (ADR-110 T1) | `node --test tests/qh-core-parity.test.mjs` |
| D5 | ADR-111's rules and the parity scenarios answer the same in Go as in Node (ADR-113); decision context runs in Go | `node --test tests/go-core-parity-adr-111.test.mjs` |
| D6 | `hooks.json` is the only thing that selects the hook implementation (ADR-110 Decision 5) | `node --test tests/qh-launcher.test.mjs` |

## Concept Ownership (DRY)

| Concept | Single source | Consumers | Divergence check |
|---------|---------------|-----------|------------------|
| The record grammar (sections, the Acceptance fence, its digest) | `go/grammar/` and the reference `plugin/lib/record.py` | `go/checks/`, `core/internal/verify/` and the hook corpus reader `core/hooks/decisioncorpus.go` (ADR-092, ADR-137) | `node --test tests/gates.test.mjs tests/decision-context-parity.test.mjs tests/decision-context-replay.test.mjs` |
| The order and outcome of check runs | `checks.jsonl`, written only by `core/hooks/cli_check_record.go` | `core/hooks/ledger.go` | `node --test tests/qh-check.test.mjs` |
| The ledger row formats the native hooks and explicit check runner share | Go hook writers and `core/hooks/cli_check_record.go` | `core/hooks/json.go`, `core/hooks/eventlog.go`, `core/hooks/ledger.go` | `node --test tests/hook-goldens.test.mjs` |
| The required checks before main moves | `.github/rulesets/main.json` (read back from the forge by `land.mjs`) | `land.mjs`, `release-evidence.mjs` | `node --test tests/land.test.mjs` |
| What counts as a recorded review | `qh host-review` (`core/hooks/cli_review.go`) | `release-evidence.mjs` | `node --test tests/review-ledger.test.mjs` |
| The mutation catalogue for a source | `tests/mutations/` (one file per mutated source, ADR-091) | `scripts/mutate.mjs`, CI shards, `.githooks/pre-commit` | `node --test tests/package.test.mjs` |

## Composition Root

| Root | Constructs | Check |
|------|------------|-------|
| `plugin/hooks/hooks.json` | every hook command the host runs, with its matcher and timeout | `node --test tests/package.test.mjs` |
| `plugin/scripts/qh-hook.sh` | verified launch of the Go binary | `node --test tests/qh-launcher.test.mjs` |
| `core/cmd/qh/commands.go` | the `qh` subcommands | `node --test tests/go-plugin.test.mjs` |
| `.quality-harness.json` | the project's `check` and `fastCheck`, which `qh-check` runs | `node --test tests/qh-check.test.mjs` |

## Test Doubles

| Fake | Stands in for | Contract (what must hold) | Check |
|------|---------------|---------------------------|-------|
| `tests/hook-golden.mjs` (sandbox and fixture repositories) | a host session on the machine | byte-exact stdout, stderr, exit and ledger rows per scenario, recorded with nothing of the machine | `node --test tests/hook-goldens.test.mjs` |
| the `exec` seam of `release()` in `scripts/release.mjs` | git and gh | every step decided from what the fake answers, nothing from state files | `node --test tests/release.test.mjs` |
| the forge world in `tests/land.test.mjs` | the forge's check-runs and rules | a landing moves main only when the newest required check-run succeeded | `node --test tests/land.test.mjs` |

## Trust & Data Boundaries

| Boundary | Crossing rule | Check |
|----------|---------------|-------|
| An agent's commit or push from a tool call | project checks are optional; reviewer and ledger guards remain (ADR-130) | `node --test tests/optional-check.test.mjs` |
| A commit or push git runs, however launched | no check refusal; only post-commit session tracking is installed (ADR-130) | `node --test tests/optional-check.test.mjs` |
| A read-only role's tools | no edit, commit or push; other changes are reported at SubagentStop (ADR-060) | `node --test tests/observed-events.test.mjs` |
| The state directory | written only by its tools; a hook-visible write is refused unless `"ledgers": "warn"` (ADR-117 T1) | `node --test tests/ledger-writes.test.mjs` |
| A task's log rows | written by `adr-verify` with a receipt; an uncommitted row without one fails `adr-lint` (ADR-117 T2) | `node --test tests/log-receipts.test.mjs` |
| The paths around the evidence | every side door is listed with its state, and a new one fails (ADR-113 T3) | `node --test tests/side-door-sweep.test.mjs` |
| `main` on the forge | only a sha whose required checks passed reaches it; `land.mjs` gets them on `land/<sha>` first (ADR-118) | `node --test tests/land.test.mjs` |
| A release | only on `release-evidence` success (CLAUDE.md §13) | `node --test tests/release-evidence.test.mjs` |
| What reaches the public repository | no personal path is tracked (CLAUDE.md §6) and every tracked path fits a Windows clone (CLAUDE.md §7) | `node --test tests/path-length.test.mjs` |

## Superseded

- An advisory decided by parsing a command's text rather than by observed events (ADR-041, ADR-042, ADR-047, ADR-048,
  ADR-058, ADR-059) — superseded by ADR-060 (advisories react to observed events).
- A quoted separator is not a joiner (ADR-056) — withdrawn.
- ADR-110 Decision 4 as first written, "the core starts no detached process" — narrowed by its amendment of 2026-10-17
  (ADR-080's and ADR-065's measured waits).
- `lifecycle.mjs` as one file holding every rule — split by event family into `on-*.mjs` (BACKLOG §375, stage D);
  `docs/research/2026-10-10-lifecycle-seams.md` and `docs/research/2026-10-10-lifecycle-shape.md` describe the file before
  that split.
