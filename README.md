# Quality Harness

A [Claude Code](https://claude.com/claude-code) plugin that records what actually ran when an
agent says work is done.

An agent's "all tests pass" reads the same whether it ran the right tests, the wrong ones, or
none. Quality Harness runs the check itself and writes the command, its exit code, the commit and
a digest of the command into a file in your repository.

## Install

**Version 5 installs the [core profile](docs/CORE-PROFILE.md) by default.** It includes
`qh`, `adr-verify`, `adr-lint`, `adr-next`, `qh-check` and the reviewer and ledger guards.
If you use slash commands, agents, workflows or automatic edit checks, read the
[upgrade guide](docs/UPDATE.md#upgrading-from-version-4) before updating.

```text
/plugin marketplace add D3-lt/quality-harness
/plugin install quality-harness@quality-harness
```

### Five-minute quickstart

Open a Claude Code session in a Git repository. Ask Claude to run `qh work-next`
in Bash. It reads the project and reports the next step. A new repository prints

```text
0 record(s), 0 accepted, 0 task file(s), 0 spec(s).

No QH corpus is in use.

Next: verify or execute the current work
  because no QH corpus is in use.
  Claim verification does not require a decision corpus.
```

With the full profile, try `/quality-harness:work` with a small change and the test you expect it to run.
If the repository already declares a trusted check in `.quality-harness.json`,
run `qh-check` to record the result. A project can start here without writing an ADR.

### Hand off a change

Give the agent the outcome, one example that would prove it and anything
that must stay unchanged. Name any choice that still needs a person.

> Let a librarian export today's loans. A returned book stays out of the
> file. Keep the existing preview unchanged. The librarian will choose
> CSV or JSON. The loan filter can be tested independently.

If you use ADR tasks, put the question in the header of just the task that must wait.

```markdown
**Awaiting-decision:** Should the export use CSV or JSON?
```

`qh adr-next docs/adr --brief` lists those task IDs in `awaiting_decision`
when their prerequisites are met. They count as stopped. Use `--task ADR-001/T1`
with the actual ID to read the question. Record the answer and remove the
header to make the task eligible again. `qh work-next --json` identifies the
files in `tasksAwaitingDecision` for active, accepted records.

### Turn features off

- To pause the plugin, run `claude plugin disable quality-harness@quality-harness`
  in your terminal and start a new session. Use `claude plugin enable quality-harness@quality-harness`
  to turn it back on. Existing project records stay in place.
- To use skills and automatic checks, [build the full profile](docs/CORE-PROFILE.md#full-profile)
  from the matching release checkout. Load one profile per session.
- To allow ledger writes with a warning, set `"ledgers": "warn"` in the project’s
  `.quality-harness.json`. This weakens the guard. Use the default for normal work.

The [Go bundle](docs/INSTALL.md) runs offline. See the [glossary](#glossary)
for terms used in reports.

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
the command invalidates the entry · duration. The tool writes the line. A [replay](docs/REPRODUCE.md)
in a trusted clone checks the current result. The row alone cannot authenticate its author.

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
| **Claude Code** | Evidence commands and write guards. Full adds skills, agents and workflows. | Linux, macOS and Windows in CI |
| **MCP clients** (Claude Desktop, Cursor, Codex, OpenCode) | Read-only gates through `qh qh-mcp` | On macOS, Cursor discovered the tools and Codex and OpenCode called `qh_adr_next`. [Client setup](docs/mcp.md) |
| **Any shell or CI, no AI** | Run individual gates in `bin/` or use `qh <gate>`. Each returns an exit code for CI. | This repository gates itself with them |

Recording acceptance evidence requires a shell. The full profile includes optional
Codex review and advice skills for Claude Code.

## Measured results

Seven cases had five runs per arm in the September 3, 2026 report. Eight
current cases lack that comparison. The run build and model version were unrecorded.

| case | with | without | Δ |
|---|---|---|---|
| adr-write-consults-the-corpus | 1.00 | 0.00 | +1.00 |
| done-needs-tool-written-evidence | 0.76 | 0.00 | +0.76 |
| fence-warning-omitted | 0.84 | 0.32 | +0.52 |
| other four measured cases | | | −0.07 to +0.04 |

See the [per-case results and limitations](docs/BENCHMARKS.md#eval-coverage-and-results).
These prompts measure specific behaviours. They cannot establish how often an
agent will falsely claim success in your project. Among self-assessing coding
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

Both profiles run the same Go binary. In core, run `qh <gate>` for a gate
without its own launcher. For example, `qh adr-debt docs/adr` checks deferred work.
Use `qh ci --help` for uniform CI exit codes.

### Full profile

The following inventory describes the [optional full installation](docs/CORE-PROFILE.md#full-profile).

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

For a large numbered corpus, start with `qh adr-next docs/adr --brief`.
It groups ready IDs by the next action. Use `qh adr-next docs/adr --task ADR-112/T1`
with an ID from that list. Skip the first call when you know the ID.
The command preview is untrusted text. Read the task before running anything.
[The MCP tool accepts the same requests.](docs/mcp.md#read-a-large-corpus-with-less-context)

For a Go task with **Proof map:** v1, `qh step docs/adr --task ADR-001/T1`
returns one action as JSON without running tests. Substitute your task and step IDs.
Review the Acceptance, run `qh adr-verify FILE --steps S1` and confirm that
the locked test failed for the intended reason. After implementing S2, run
`qh step docs/adr --task ADR-001/T1 --check S2` in a trusted Git checkout.
This runs the named Go tests through S2 with `GOFLAGS` cleared. It checks
the current tree each time and saves no progress. If a test fails, fix the
first failing step. A skipped test or manual proof needs separate review.
At `verify_acceptance`, run the full Acceptance with `adr-verify`. A later
failure for the same Acceptance reopens the task and blocks dependants.

If you lose your place after confirming the initial failure, run
`qh step docs/adr --task ADR-001/T1 --resume` in a trusted checkout.
It reruns the named Go tests and reports the first failing step in plan order.
If the steps being checked mix Go with another test runner, use the normal
task workflow. The command asks for review at a manual proof or a step
with only previously checked tests. A missing or skipped result cannot
advance the plan.
If all named tests pass, `verify_acceptance` still requires the full Acceptance.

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

## Glossary

| Term | Meaning |
|---|---|
| ADR | Architecture decision record. It describes a choice and the files it governs. |
| Ready-for-ADR | The spec has resolved its open questions and bound the required facts to tests. Those tests can still fail. |
| `Covers:` | The spec facts or scenarios a task implements. |
| Proof map | The links from task steps to the checks that demonstrate them. |
| Acceptance fence | The fenced shell command a task promises to run. |
| Verification Log | The task section where `adr-verify` records each run and the command digest. |
| Mutant | A deliberate change that should cause a test to fail. The test that catches it kills it. |
| Receipt | Local evidence that ties a log row to a tool invocation. It stays in the clone. |
| `UNPROVEN` | There is insufficient evidence for the claim. Check the reason before relying on it. |
| `strictFrom` | The first ADR number subject to strict content checks. Earlier records still need evidence. |

For a small task, see the [compact example](docs/SHORT-TASK.md). Use
[`qh adr-context --index` and `--audit`](docs/DECISION-AUDIT.md) to explore an existing corpus.

## Developing the plugin

See [CONTRIBUTING.md](CONTRIBUTING.md) to build the plugin, run the checks and test mutations locally.

## License

Quality Harness is licensed under the [Apache License, Version 2.0](LICENSE).
[NOTICE](NOTICE) preserves the MIT notice for work released through v5.1.0.
Bundled dependencies retain their [own licenses](core/cmd/qh-stage/THIRD_PARTY_NOTICES.txt).
