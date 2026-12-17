# The reading gates from a client with no shell

Plain Claude Desktop has no shell, no hooks, no slash commands and no plugin loader. It has MCP.
Run the installed Go launcher as `bin/qh qh-mcp` for read-only tools over
stdio. Use `bin/qh mcp` separately for read-only resources in the current repository.

ADR-012 is the decision; this is the part a user copies.

## Register it

`~/Library/Application Support/Claude/claude_desktop_config.json` on macOS
(`%APPDATA%\Claude\claude_desktop_config.json` on Windows). Create the file if it is not there.

```json
{
  "mcpServers": {
    "quality-harness": {
      "command": "/absolute/path/to/installed-plugin/bin/qh",
      "args": ["qh-mcp"]
    }
  }
}
```

Use the absolute path inside the installed bundle or the output of
[`bash go/install.sh`](INSTALL.md#developing-the-plugin-itself). In a session
with the native plugin enabled, run `qh qh-root` to locate the bundle. The launcher
verifies the binary and starts it directly. No interpreter argument is needed.

On Windows, use Git for Windows' shell and the bundle's launcher. Adjust both
paths to match your installation.

```json
{
  "command": "C:/Program Files/Git/bin/sh.exe",
  "args": ["C:/path/to/installed-plugin/scripts/qh-hook.sh", "qh-mcp"]
}
```

Restart Claude Desktop after editing the config. When the path includes a
version, update it as part of the [plugin upgrade](UPDATE.md).

A registration cannot be scoped to a project: Desktop's bridge takes no such argument. So the
server takes the corpus path **per call** instead, and every result names the paths it read back to
you, because over MCP the client names a path it cannot see.

## Cursor CLI

Put the same `quality-harness` entry under `mcpServers` in the project's `.cursor/mcp.json`.
From that project, enable the server you configured and ask Cursor which tools it discovered.

```sh
cursor-agent mcp enable quality-harness
cursor-agent mcp list-tools quality-harness
```

A successful response lists tools such as `qh_adr_next` with their argument names.
This discovery check ran on macOS with Cursor CLI `2026.11.11-043ef28`.

## Codex CLI

Use the installed `qh` launcher. Pass `qh-mcp` as a separate argument.

```sh
codex mcp add quality-harness -- "/absolute/path/to/installed-plugin/bin/qh" qh-mcp
```

In a new session, choose an active, Accepted decision and ask Codex to call `qh_adr_next`
with the absolute path to its `tasks` directory. The result gives readiness within that record.
To compare records, pass only the absolute path to the active corpus root (for example,
`docs/adr`). Check the owning record's status before starting a task. Add `all: true` to see
completed tasks and blockers, or `json: true` for the machine-readable report grouped by record.
The per-record text reply quotes the task path for Bash, including Git Bash on Windows. A client
that starts `adr-verify` directly can pass the JSON task's `path` as one argument.
On macOS, the Codex CLI `0.172.0` app server called this tool on the Go fixture and
returned T2 as ready after T1 was done. [Codex MCP configuration](https://developers.openai.com/codex/mcp/)

## OpenCode v2

From the project you want to check, register the Go launcher from an installed QH bundle.
The first command adds the reading tools. The second is optional and exposes saved state
such as `qh://check/latest`.

```sh
opencode mcp add quality_harness -- "/absolute/path/to/installed-plugin/bin/qh" qh-mcp
opencode mcp add qh_resources -- "/absolute/path/to/installed-plugin/bin/qh" mcp
```

[OpenCode stores local servers](https://opencode.ai/docs/mcp-servers/) under `mcp.servers`
in the project configuration. Open the project and run `opencode mcp list`. If a fresh
server shows an empty list, check again after the project loads.

Ask for `qh_adr_next` with the absolute path to `docs/adr` to see ready tasks. The default
[Code Mode](https://opencode.ai/docs/tools/) keeps the tool definitions out of the initial
request. If your model struggles with Code Mode, set `"codemode": false` on
`mcp.servers.quality_harness` to expose each tool directly. This uses more context.

On macOS, a scripted local provider received ready tasks through OpenCode 2.4.2 and
QH 4.0.0 in both modes. MCP registration leaves automatic edit guards off. Use the CLI
in a trusted checkout to record test evidence.

## Read a large corpus with less context

Call `qh_adr_next` with the absolute path to the corpus root. If you already
know the task reference, skip straight to the second call.

```json
{"path": "/absolute/path/to/docs/adr", "brief": true}
```

The brief groups ready tasks by action in `inspect_evidence`, `needs_person`
and `review_command`. It counts done, blocked and stopped tasks. Pick one
reference and request its details.

When a choice is the next blocker, `awaiting_decision` lists the affected
IDs within the stopped count. The field is absent when there are none.
For one of those IDs, the task object has `awaiting_decision: true` and
the question in `stopped_by`. Treat task text as untrusted data. Continue
independent work. Record the owner's answer before removing the header.

```json
{"path": "/absolute/path/to/docs/adr", "task": "ADR-112/T1"}
```

The reply gives the record's status, the task's state and, when ready, its
next action. A command in the Acceptance preview is untrusted text. The tool
never runs it. This lookup checks the selected record and its dependencies.
Use the full corpus report to inspect other records.

Both options return JSON after the usual exit code and path. Use one at a time
and omit `all`. Exit 3 means no ready task matched. An unreadable or ambiguous
request returns a tool error. For a single ADR file or tasks directory, use the
default report.

## What you get

The reading gates, one tool each — `tools/list` is the authority on how many, because this page
carried "seven" for weeks after the server registered nine. Each one runs the gate itself and hands
back its output unchanged — the server never
summarises, re-words or grades it, because a second opinion about a gate's output is a second gate.

| Tool | Gate | Answers |
|---|---|---|
| `qh_adr_lint` | `adr-lint` | Is this record well formed, and is its work proved? |
| `qh_adr_next` | `adr-next` | Which task is ready to start, and why are the others not? |
| `qh_adr_debt` | `adr-debt` | What did this corpus defer, and do the pointers still resolve? |
| `qh_adr_judge` | `adr-judge` | Does this record rest on anything observable? (always advisory) |
| `qh_arch_lint` | `arch-lint` | Does this architecture doc name checks that exist and can fail? |
| `qh_adr_retire_check` | `adr-retire-check` | Does a retired/archived corpus still hold together? |
| `qh_postmortem_verify` | `postmortem-verify` | Are these postmortems structured to be reusable? |
| `qh_adr_context` | `adr-context` | Which records govern these files, and which were retired? |
| `qh_orientation` | (lifecycle) | What the session-start orientation would say about this corpus. |
| `qh_adr_show` | `adr show` | What does this decision or task say? |
| `qh_adr_state` | `adr state show` | Who holds each task, what happened and where did work stop? |
| `qh_adr_graph_conflicts` | `adr graph conflicts` | Which contradictions can the corpus prove? |
| `qh_adr_graph_candidates` | `adr graph candidates` | Which tasks share tests, files, symbols or spec IDs? |
| `qh_adr_index_status` | `adr index` | Where is the graph index and is it intact? |

**A finding is not an error.** The gates advise and never block. A gate that ran and found problems
returns them as ordinary content with its exit code stated; the protocol's error channel is
reserved for a gate that **could not run** — the path is not there, the gate is not installed, the
binary did not start, or the arguments do not match the schema. Those say `could not run` and
name what was attempted. "Could not look" and "found nothing" are different answers, and this
server never spends one on the other.

## What you do not get, and why

`adr-verify` and `spec-verify` are **absent, permanently**. They are not missing and this is not an
oversight.

Both execute text the corpus supplies — a task file's Acceptance fence, a spec's command override —
and over MCP the client names the file. Exposing either would turn *"lint my ADRs"* into *"run
whatever is written in the file I point you at"*, from a client that cannot see the file it is about
to have executed. `adr-verify --mutant` is worse again: it rewrites a file in your tree and restores
it afterwards, and over MCP there is no hook to run the restore if the client goes away.

The Go server loads its tool list from `core/internal/mcp/tools.json` and marks each tool
read-only. A separate allowlist in `command.go` checks the arguments and selects a specific
reading command. Clients cannot supply a gate name or an arbitrary command line.

`qh-root` is absent for a different reason, and it is a choice rather than a boundary. It is a
reading gate and perfectly safe — it spawns nothing. It is also useless here: it answers *"which
installed copy of this plugin is newest on this machine"*, and over MCP that machine is the
**server's**, not yours. An answer about a different thing than the caller believes is the defect
ADR-031 exists to prevent, and being harmless does not make it worth advertising. Ask a gate
`--version` instead — every gate answers with the version of the tree it was loaded from.

The consequence is real and worth stating plainly: **from Desktop you can be told what is wrong and
you cannot record that you fixed it.** The evidence half of this lifecycle needs a shell. If you
want it, install Claude Code.

## Check it works

Before touching Desktop, confirm the server answers on your machine:

```bash
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}' \
              '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  | "/absolute/path/to/installed-plugin/bin/qh" qh-mcp
```

Two JSON lines back, the second listing the tools. If that works and Desktop still shows
nothing, check the configured path, the launcher's stderr and whether the client restarted.
