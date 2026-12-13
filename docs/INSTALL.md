# Install

The two-line install is at the top of the [README](../README.md). This page is everything the
two lines do not say: what you need, how to check it worked, what it adds to a session, and the
routes for machines that are not a Claude Code terminal. Updating is a separate page —
[UPDATE.md](UPDATE.md) — because the things that go wrong on update are different things.

The [core profile](CORE-PROFILE.md) is the default in version 5. Its quick check
is `qh work-next`. Skills, session briefings and automatic post-edit checks
require the [full profile](CORE-PROFILE.md#full-profile). If you are updating
an existing installation, [check your command paths](UPDATE.md#upgrading-from-version-4).

## What you need

- Claude Code 2.1.224 or newer for a [marketplace archive](https://code.claude.com/docs/en/plugins/marketplace-reference#archive-plugin-source).
- Git and Bash. On Windows, use Git for Windows and Git Bash. The hook runner checks
  `CLAUDE_CODE_GIT_BASH_PATH`, then `PATH` and the usual Git for Windows directories.
- `sha256sum` or `shasum` for shell launchers. Windows `.cmd` launchers use PowerShell.
- The CLI for any external reviewer you choose. For example, the Codex review and
  advice skills need Codex CLI. A project's own checks need the tools they invoke.

The marketplace archive contains precompiled Go binaries for macOS and Linux
on x86-64 and ARM64, and for Windows on x86-64. The hooks, CLI, gates and MCP
servers run without installing Node.js, Python or Go. The launchers check the
binary before running it. After installation they work offline. If the binary
is missing or its checksum differs, reinstall the bundle.

A source checkout can provision a matching **released** core in
`CLAUDE_PLUGIN_DATA/qh/<version>/` at SessionStart or with
`sh plugin/scripts/qh-hook.sh fetch`. This path needs `curl` and a checksum tool.
`QUALITY_HARNESS_QH_FETCH=off` disables the download. To try local changes,
build the plugin from source instead. The download only contains published code.

The plugin ships no project-specific paths, test commands or policy. It reads the repository it
is run in.

## Install into Claude Code

In a Claude Code session:

```text
/plugin marketplace add D3-lt/quality-harness
/plugin install quality-harness@quality-harness
```

The install summary says either `Plugin is now active.` or `Run /reload-plugins to activate.` —
do what it says. If `/reload-plugins` warns that it would invalidate the prompt cache, run
`/reload-plugins --force`.

From a shell, without a session (installs to user scope unless `--scope` says otherwise; the
plugin loads at the next launch):

```bash
claude plugin marketplace add D3-lt/quality-harness
claude plugin install quality-harness@quality-harness
```

Scopes, from Claude Code's documentation: **user** (you, every project — the default), **project**
(every collaborator, written to `.claude/settings.json`), **local** (you, this repository only).

## Check it worked

Four commands, each answering a different question. Run them rather than trusting this page.

```bash
claude plugin list                             # installed, version, scope, enabled
adr-lint --version                             # which copy a bare gate name reaches — path included
qh qh-root                                     # active installation
qh qh-doctor                                   # installed commands, version and drift
```

`adr-lint --version` answers with the version **and the directory it was loaded from**. That is
the line to read when two gates seem to disagree: on a machine with more than one copy, a bare
name can reach either.

To see the inventory and what it costs in context before deciding to keep it:

```bash
claude plugin details quality-harness
```

It reports the skills, agents and hook events the installed version carries, and the always-on
context cost per session; each skill costs more only when it fires. The numbers are measured by
the CLI for the version you have and are deliberately not written here — every count this page
carried went stale (the hook-event count was three short within a month).

## What it adds to a session

- **Full profile only.** Skills such as `/quality-harness:work` and
  `/quality-harness:adr-write`, agents, workflows and automatic briefings.
  Core runs only the two write guards before tool use.
- **Hooks** run while the plugin is enabled. `plugin/hooks/hooks.json` lists the registered events.
  Project checks are optional. Run `qh-check` to record a check or `qh-check --commit` to commit after it passes.
  The hooks enforce these guards:
  - **The reviewer guard (ADR-060).** A role you spawned read-only may not edit, commit or push.
  - **The ledger guard (ADR-117).** A write into the repository's state directory, where `qh-check`
    and `adr-verify` keep their evidence, is refused when the hook can see it: an Edit, Write or mrw
    write, a shell redirection or `tee` there. Reads pass, and so do the tools' own runs; a program
    that writes the file itself is not seen. `"ledgers": "warn"` turns the refusal into a warning.

  Nothing else blocks.
- **Status line (user-wired).** The plugin cannot set Claude's `statusLine`. Keep that command (and any `refreshInterval`). Feed the same `$input` to the script and append its stdout — one line, or empty:
    qh=$(qh statusline <<< "$input" 2>/dev/null)
    [ -n "$qh" ] && printf '%s\n' "$qh"

- **`bin/` on the Bash tool's `PATH`** while the plugin is enabled. Both profiles
  supply `qh`, `adr-lint`, `adr-verify`, `adr-next` and `qh-check`. Use `qh <gate>`
  for other commands. The full profile also supplies separate launchers for them.
- **No MCP server, LSP server or settings** are declared by the manifest. Register
  `qh qh-mcp` with the clients you use. See [MCP setup](mcp.md).

If a distribution channel strips `bin/`, the command launchers will be missing.
Use the full archive or a local build. With the rest of the bundle intact you can
also run `sh "$CLAUDE_PLUGIN_ROOT/scripts/qh-hook.sh" adr-lint --version`.

## A guided first run

Paste this into Claude Code after installing, and it will show you what it added rather than
telling you:

```text
Install the Quality Harness plugin and show me what it added.

1. Run: /plugin marketplace add D3-lt/quality-harness
2. Run: /plugin install quality-harness@quality-harness
3. Restart when prompted, then run `qh qh-root` and list the gates in its bin/ directory.
4. Tell me which lifecycle stage my repository is at by running
   `qh work-next`. It reads the corpus and reports the next stage.
5. Summarise in three lines: what got installed, what it will do the next time I
   ask for substantive work, and what it will NOT do without me asking.
```

Then: [TUTORIALS.md](TUTORIALS.md) for ten minutes on a throwaway repository, or
[ONBOARDING.md](ONBOARDING.md) for the first week.


## Report what the readers say about your corpus

One command runs every reader this plugin ships over your repository — `work-next`, `adr-state`,
`adr-next` per task directory, `adr-lint` per record, the SessionStart orientation, `corpus-report`
— and prints what each said, side by side, with the disagreements between them computed:

```bash
qh corpus-probe --json
```

Review the report before sharing. Reader paths use repository-relative names or
placeholders. The hashes identify what ran. The optional `--sweep` mode **executes
task Acceptance commands**. Inspect the commands and obtain the corpus owner's
permission before using it. Set `--sweep-budget` to limit the time it can take.

Two more modes read saved reports and run nothing: `--diff <before.json> <after.json>` prints what
changed between two reports of one corpus, and `--attest <label> <report.json>` prints the
counts-only attestation (taken from `corpus-report` and marked `countsFrom` when `work-next` did not
answer).

The full profile’s `/quality-harness:corpus-chaos` skill describes how to probe
a corpus with its owner's permission, inspect the output and share a report.

Its Chaos section goes further: on a scratch copy of the corpus, never the repository itself,
it applies hostile names, encodings, binary, time, corrupted ledgers, aborts and locks drawn
from a printed seed, then builds whole hostile corpora. It reports each finding with the command
that replays it. Four such rounds, on macOS and Windows, re-cut v2.110.0 three times before its tag.
On Windows, clone the corpus with `git clone -c core.longpaths=true`, or a long path fails at the
clone rather than in a reader.

## Bare gate names outside a session

Inside a Claude Code session, `bin/` is on `PATH`. Outside the session you can
invoke a command by its full path or put `~/.claude/bin` on your shell's `PATH`
and install forwarders. In a session with the native plugin enabled, run

```bash
qh sync-standalone --link           # preview changes
qh sync-standalone --link --apply   # create or update forwarders
```

Forwarders resolve the installed bundle each time you use them. With `--apply`
alone the installer pins new commands to the current bundle. Keep that version
on disk if you use pinned commands.

## Claude Desktop, and any other MCP client

Run `bin/qh qh-mcp` to serve read-only tools over stdio. It can lint a record,
show readiness, query the decision graph and describe the session context. It
does not run Acceptance commands or write verification evidence. Use `tools/list`
to discover the tools. [mcp.md](mcp.md) covers registration and a local probe.

Two facts that belong here rather than there:

- **Use an absolute path to the installed launcher.** A cache path pins a version.
  If you build from a checkout, use the generated `bin/qh` in the output
  directory with `qh-mcp` as its argument. [UPDATE.md](UPDATE.md) covers switching versions.
- **From Desktop you can be told what is wrong; you cannot record that you fixed it.** The evidence
  half of the lifecycle — `adr-verify` — needs a shell (ADR-012 rules it out over MCP; whether a
  digest-confirmed run may lift that is an open owner decision, 2026-09-23). The same limit applies
  in other MCP clients. [Cursor CLI setup and discovery check](mcp.md#cursor-cli)

## Codex

Codex CLI can call the reading gates over MCP. Register the server, then ask which task is
ready within an active, Accepted decision. [Codex CLI setup](mcp.md#codex-cli)

For a different-lineage review from Claude Code, install and authenticate Codex CLI.
The full profile’s `codex-review` and `codex-advise` skills invoke it directly.

## No AI at all: CI and Makefiles

Run the launchers under the installed `bin/` directly. To build the same layout
from a Git checkout, use the [local installer](#developing-the-plugin-itself).

⚠ **On Windows, clone with `core.longpaths`:**

```cmd
git clone -c core.longpaths=true https://github.com/D3-lt/quality-harness.git
```

Measured 2026-09-18 on Windows 11 with a default Git for Windows (which does not set `core.longpaths`):
the longest tracked path in this repository was 149 characters, so MAX_PATH left **110 characters for
the checkout root**, and a clone under a longer root fails with `Filename too long ... unable to
checkout working tree`. It is 157 since 2026-09-22, because retiring a record moves it from `docs/adr/`
to `docs/adr-archive/` (eight characters more); `adr-lint` now advises on a new task whose archived
path would pass 140, so the ceiling stops rising. A GitHub `windows-latest` runner checks out at
`D:\a\quality-harness\quality-harness` — about 36 characters — so CI cannot see this; a profile
path, an OneDrive-redirected Documents folder or any nested workspace can. The flag is per-clone and
needs no global configuration.

```bash
./core/bin/plugin/bin/adr-lint docs/adr/ADR-001-skills-are-never-linked.md   # local build
adr-lint docs/adr/ADR-001-skills-are-never-linked.md                         # installed on PATH
```

An error returns a non-zero exit code. Advice alone leaves the check passing.

Use `qh ci <gate> ...` when the job needs to distinguish findings from a
check that could not run. Direct commands keep their historical status
codes. Run `qh ci --help` for the supported modes.

| Exit | CI meaning |
| --- | --- |
| 0 | Pass or advice only |
| 1 | Finding or completed check failed |
| 2 | Invalid arguments or unsupported mode |
| 3 | Unproven evidence or no work |
| 4 | Input unavailable or check could not run to completion |

For example, `qh ci adr-lint docs/adr/ADR-001-skills-are-never-linked.md`
checks one record. `qh ci qh-check` runs the declared project check.
`qh ci adr-verify --reproduce TASK` requires a reviewed, clean checkout.
See [reproducing changed tasks](REPRODUCE.md#review-a-push-in-trusted-ci)
before enabling it. Check the process status even if a report was written.
A launcher failure can precede any gate result.

## Developing the plugin itself

Use a Git checkout, the Go toolchain specified in `core/go.mod` and a new output
directory. The default destination is `core/bin/plugin`.
Use `--plugin` for the version default, `--core` for evidence commands and
write guards, or `--full` for the complete workflow described here.

```bash
bash go/install.sh --full ./core/bin/plugin
./core/bin/plugin/bin/adr-lint --version
claude --plugin-dir ./core/bin/plugin
```

The installer builds for this computer. Use a fresh directory for each build.
A plugin loaded with `--plugin-dir` takes precedence for that session. Outside the
session, use the generated paths above to check your build. The source `plugin/`
directory also contains historical commands for `bash scripts/selftest.sh`.
That maintainer suite still needs Node.js and Python.

## Uninstall

```text
/plugin uninstall quality-harness@quality-harness
```

Or `claude plugin uninstall quality-harness@quality-harness` from a shell. What that does **not**
remove: previous versions under `~/.claude/plugins/cache/quality-harness/`, and any forwarders you
created under `~/.claude/bin/`. Delete both by hand if you want a clean machine; the forwarders
will otherwise report that no plugin resolves, which is correct.
