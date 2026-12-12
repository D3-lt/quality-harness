# Quality Harness

A [Claude Code](https://claude.com/claude-code) plugin that records what actually ran when an
agent says work is done.

An agent's "all tests pass" reads the same whether it ran the right tests, the wrong ones, or
none. Quality Harness runs the check itself and writes the command, its exit code, the commit and
a digest of the command into a file in your repository.

## Install

```text
/plugin marketplace add D3-lt/quality-harness
/plugin install quality-harness@quality-harness
```

Then, in your repository, run `/quality-harness:work` and ask for work as usual.

This tree builds one Go executable for the hooks, CLI, gates and MCP servers. The
[plugin bundle](docs/INSTALL.md) includes it and runs offline. To try the changes
before a marketplace release, [build a local plugin](#developing-the-plugin).

- [docs/TUTORIALS.md](docs/TUTORIALS.md): ten minutes with a throwaway repo, a real test, and a
  test that cannot fail being caught.
- [docs/ONBOARDING.md](docs/ONBOARDING.md): the first week.
- [docs/INSTALL.md](docs/INSTALL.md): requirements, Windows, Claude Desktop and other MCP
  clients, CI-only use, uninstalling.
- [docs/UPDATE.md](docs/UPDATE.md): updating, and what stays old when you do.
- [docs/architecture.md](docs/architecture.md): how the plugin and this repository are put together, read from the tree.

## A recorded run

```text
- 2026-09-03 · 1d9381f* · exit 0 · `python3 -m unittest -v test_duration` · acceptance-sha256:b43e2374… · ms:75
```

Date · commit (`*`: the tree was dirty) · exit code · command · digest of the command, so editing
the command invalidates the entry · duration. The tool writes the line; a model does not.

## What it does

- **Runs the check itself.** `adr-verify` runs a task's acceptance command and records the
  result. `qh-check` runs your project's declared check and records it, with the machine load at
  the start and end; a pass taken above the core count is marked unattributable.
- **Tests the promise your change makes.** The agent chooses a condition that could break it.
  For a retryable order submission, lose the reply after the order is saved, retry, and check
  that the customer still sees one order.
- **Checks that tests can fail.** A mutation campaign breaks one mechanism at a time and reports
  every test that did not notice.
- **Checks are optional.** No commit or push refusal, check-demanding nag, or automatic baseline.
- **Advises; the sanctioned refusals are the ones listed here.** Every gate reports and lets work continue, except:
  - a reviewer agent the plugin started read-only cannot edit, commit or push;
  - an agent's write into the check ledgers, through a tool or a redirection the hook can see, is
    refused; `"ledgers": "warn"` turns this into a warning.

  A failing check still exits non-zero, for CI.
- **Says when it could not look.** A check that could not run reports `UNRUN`, `PARTIAL` or
  `UNPROVEN`, never a result it did not observe.
- **Keeps decisions next to the code.** Decision records (ADRs), one file per decision, with task
  files whose readiness and evidence are computed from the files, not from a status someone typed.

## What it costs

- A task states how it will be checked before the code is written.
- The full mutation campaign is for CI and releases, not every edit.
- In the 2026-08-28 evaluation, the plugin run took 91 turns against 39 and cost 2.35× as much.
  There was one run per arm. Typical adopter cost remains unmeasured. [Benchmarks](docs/BENCHMARKS.md#what-it-costs)
- It runs the check you declare (`check` in `.quality-harness.json`) and has no opinion about your
  language or test runner.
- `adr-lint` judges decision records against its own template. A MADR or Nygard record under an
  `adr/` or `decisions/` directory is linted against that template and fails on the sections it
  lacks. `work-next` and `adr-state` read any record's Status.

## Who it is for

People who let agents write code they have to maintain. Not a linter or a formatter, and not worth
it on a throwaway prototype.

## Supported tools

| | What you get | Tested |
|---|---|---|
| **Claude Code** | Skills, hooks, workflows and every gate | Linux, macOS and Windows in CI on every push |
| **MCP clients** (Claude Desktop, Cursor, Zed, Codex) | The read-only gates, through the bundled `qh-mcp` server | Server tests in CI. On macOS, Cursor CLI discovered the tools and Codex CLI called `qh_adr_next`. [Client setup](docs/mcp.md) |
| **Any shell or CI, no AI** | Run individual gates in `bin/` or use `qh <gate>`. Each returns an exit code for CI. | This repository gates itself with them |

`qh-mcp` exposes the reading gates. Recording acceptance evidence requires a shell.
Claude Code can also use the optional Codex CLI for a different-lineage review or second opinion
(`codex-review`, `codex-advise`).

## Measured results

With and without the plugin, five runs per arm, 2026-09-03:

| case | with | without | Δ |
|---|---|---|---|
| adr-write-consults-the-corpus | 1.00 | 0.00 | +1.00 |
| done-needs-tool-written-evidence | 0.76 | 0.00 | +0.76 |
| four general code-quality cases | | | −0.07 to +0.04 |

The plugin changes what the model does when the task is about verification, and not when it is
ordinary good practice. Method, caveats, cost and this repository's own corpus figures:
[docs/BENCHMARKS.md](docs/BENCHMARKS.md). The problem it addresses: among self-assessing coding
agents, 75.8% of failures are false successes, and LLM judges do not exceed AUROC 0.65 at catching
them ([sources](docs/research/2026-08-28-verification-is-the-bottleneck.md)).

On SWE-bench Verified (ADR-106, scored 2026-10-18) the plugin did not show fewer false completions:
**GUARD NOT MET** on both models, at +70% (Sonnet 5.5) and +49% (Opus 5.5) cost per attempt.
Configuration and caveats: [docs/BENCHMARKS.md](docs/BENCHMARKS.md), the section "Does the plugin
make an agent's "done" true more often?".

Measure your own corpus. The report is read-only and never runs your acceptance commands:

```bash
qh corpus-report docs/adr
```

## What it includes

Skills, invoked as `/quality-harness:<name>`:

- `work`: main-session coordinator for substantive development.
- `spec-write`: requirements as facts bound to tests.
- `adr-write`: a proposed, executable decision record.
- `adr-execute`: execute an Accepted record task by task, with tool-written evidence.
- `adr-retire`: archive records without losing their authority or open obligations.
- `arch-write`: current-state architecture map and audit.
- `execution`: a bounded change with fresh evidence.
- `review`: code review with risk routing.
- `mutation-audit`: break a mechanism and measure whether anything notices.
- `corpus-chaos`: run every reader over a corpus you do not own, then break a scratch copy of it.
- `postmortem`: structured learning from a material failure.
- `codex-review`, `codex-advise`: a fresh-context Codex review or second opinion.
- `quality-policy`: the shared scope, simplicity and evidence contract.
- `operating`: what is installed, whether a gate is stale, how to read a finding's severity.
- `lane-poc`: the FIX / PoC lane: a red test, the smallest change, a proof of how it works and fails; ends "waits main".
- `lane-hotfix`: the HOTFIX lane for a production fault: a reversible change behind a door, one probe, a same-day follow-up.
- `debug`: find the cause of a failure from the real input and fix the whole class.

Gates, on `PATH` while the plugin is enabled:

- `spec-verify`: every fact in a spec is bound to a test.
- `adr-lint`: a record's grammar, coverage, evidence and dangling pointers.
- `adr-verify`: runs a task's acceptance command and writes the evidence.
- `adr-judge`: whether a record rests on anything observable. Advisory only.
- `adr-next`: task readiness computed from the task files.
- `adr-debt`: deferred items and open follow-ups.
- `adr-retire-check`: a retirement keeps authority and obligations.
- `arch-lint`: an architecture document against the code.
- `postmortem-verify`: a postmortem's claims against its evidence.
- `qh-check`: runs the project's check and records the result and the load.
- `qh-mcp`: the reading gates over MCP.
- `qh-root`: the installed plugin root.

Use `qh work-next`, `qh adr-state`, `qh adr-context`, `qh corpus-report` and
`qh corpus-probe` to read the corpus. Run `qh --help` for all commands.

Workflows, for costly cases only: `quality-cycle` (high-risk review), `consensus` (an open design
decision that is costly to reverse), `review-ring` (one review, at most one fix, then
revalidation).

Hooks: leaf agents, descriptive evidence, artifact gates, the reviewer guard and the ledger guard
above. A session-start notice reports standalone copies of the gates that have drifted from the
plugin. Run `qh sync-standalone --link` to preview repairs and add `--apply` to install forwarders.

## Requirements

- Claude Code 2.1.224 or newer to install the marketplace archive. On Pro, enable dynamic workflows in `/config`.
- Git, Bash (Git Bash on Windows) and `sha256sum` or `shasum`. Windows command launchers use PowerShell.
- The bundled plugin needs no Node.js, Python or Go installation. Project checks and task
  acceptance commands use your project's own tools.
- Install the Codex CLI if you use the optional Codex skills. Other review hosts need their own CLI.

## Developing the plugin

Build from a Git checkout with Go 1.27 or newer. The installer uses a new directory
so it cannot overwrite an existing plugin.

```bash
bash go/install.sh --plugin ./core/bin/plugin
./core/bin/plugin/bin/qh --help
./core/bin/plugin/bin/adr-verify --help
claude --plugin-dir ./core/bin/plugin
```

`core/cmd/qh-stage` assembles the local plugin and the release payload from the
same templates. The source tree under `plugin/` also holds historical Python
and Node programs used by the maintainer tests. Those programs stay out of both
installations. The workflow files run in Claude Code's workflow host.

Run `bash scripts/selftest.sh` for the maintainer suite, which still uses Node.js
and Python. Use explicit working-tree paths to avoid testing an older installation.
See [CLAUDE.md](CLAUDE.md) for the repository rules.

This repository gates itself with the same tools, and [docs/BACKLOG.md](docs/BACKLOG.md)
records each time its own checks were wrong.

## License

MIT. See [LICENSE](LICENSE).
