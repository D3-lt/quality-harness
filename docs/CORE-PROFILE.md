# Core profile

Version 5 installs core by default in the marketplace and from a source checkout.
Version 4 installed the full workflow. Core provides evidence commands and two
write guards. The [upgrade guide](UPDATE.md#upgrading-from-version-4) covers
changes to existing command paths and automation.

| From a version 5 checkout | Profile |
|---|---|
| `bash go/install.sh --plugin DIR` or no arguments | Core |
| `bash go/install.sh --core DIR` | Core |
| `bash go/install.sh --full DIR` | Full |

To build core from a [development checkout](../README.md#developing-the-plugin),
choose a new directory.

```bash
bash go/install.sh --core ./core/bin/evidence
./core/bin/evidence/bin/adr-verify --help
claude --plugin-dir ./core/bin/evidence
```

Load only one profile in a session. They use the same plugin name. If the full
plugin is already enabled, disable it before trying core.

In your project, use the installed `bin/adr-verify`, `bin/adr-lint`, `bin/adr-next`
and `bin/qh-check` launchers. These run the same checks as a full installation,
including the full set of lint rules. The `bin/qh` launcher can also run other
native commands explicitly. Both profiles use the same Go binary and verify its
checksum on launch. Your project's check and acceptance commands still need
their own tools.

`Enforced-by` resolves a bare gate name against actual files in the project's
or the plugin's `bin/` directory. Core omits some launchers. For example,
`qh spec-verify` works, but `Enforced-by: spec-verify` can still produce
advice if neither directory contains that launcher.

Core registers only a `PreToolUse` hook. For the harness's read-only reviewer
roles, it refuses edit tools and shell requests to commit or push. The ledger
guard refuses writes to the repository's evidence directory when it can identify
the target in the tool arguments. A program's internal writes can go unseen.
Setting `"ledgers": "warn"` in `.quality-harness.json` keeps the ledger warning
and allows the write.

Core leaves out agent definitions, skills, workflows, templates and evals.
There is no automatic session briefing, decision injection, post-edit check,
reviewer change report or end-of-turn check. For existing automation, check
for slash commands, automatic hooks and paths to optional launchers before
upgrading. In particular, change `bin/qh-mcp` to `bin/qh qh-mcp` with
`qh-mcp` as the first argument. The full profile keeps those paths.

## Full profile

To keep the full workflow, build it from the matching release checkout with
Go installed. Use a fresh directory and disable the marketplace installation
before starting the session.

```bash
bash go/install.sh --full ./core/bin/full
claude --plugin-dir ./core/bin/full
```

## Measured hook cost

On a local Apple M5, macOS arm64, development builds on the 4.0.0 base
(2026-12-12), the two installs used the same binary. One command was registered
in core and 14 across ten events in full. An edit matches only a subset.

| Serial hook wall time | Core | Full |
|---|---:|---:|
| Session start | No hook | 75 ms |
| Prompt submission | No hook | 32 ms |
| Before Edit | 31 ms | 46 ms |
| After Edit | No hook | 99 ms |
| Before and after the same Edit | 31 ms | 145 ms |

These are medians of seven runs after a warm-up. The fixture was a Git repo
with one committed text file, no remote and no decision corpus. Each round sent
a fresh session id and JSON event to the matching registered commands, ran them
serially with the normal checksum checks, and timed the processes to exit.
The branch report correctly identified unavailable remote CI. These measurements
exclude the editor, model calls, network time and the cost of optional reviews.
Larger corpora and parallel hook hosts can have different timings.

### A checkout with decision history

A second run on the same host used a clean local clone of `c6e389f305`
with its remote removed. Both builds came from the same test manifest for
the next major. The native binaries matched by SHA-256. Each round used a
new session and a simulated Edit of `core/hooks/lifecycle.go`. No file
changed. The full Stop hook correctly reported that the edit had no effect.

| Median wall time for a simulated event | Core | Full |
|---|---:|---:|
| Session start | No hook | 342 ms |
| Prompt submission | No hook | 34 ms |
| Before Edit | 33 ms | 135 ms |
| After Edit | No hook | 111 ms |
| Before and after the same Edit | 33 ms | 245 ms |
| Stop after that Edit | No hook | 467 ms |
| Session end | No hook | 455 ms |

The full session start ran the lifecycle hook (309 ms) and branch brief
(33 ms). After Edit, the two checks shared one launch (62 ms) and the
lifecycle hook took 49 ms. Each figure is the median of seven measurements
after a warm-up, alternating profile order. Combined medians use the sum
within each round. Stop and session end are separate events. Their times
depend on the state being reviewed. These figures measure local hooks only.
Model-driven workflows such as panels and consensus need separate trials.
