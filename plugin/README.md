# quality-harness

A development lifecycle whose claims are backed by tool-written evidence. Decisions get records,
records get tasks, and a task is done when a tool ran its check and wrote down what happened.
It also breaks your code on purpose, to show that a passing test can fail.
When planning a change in your project, the agent asks which real condition could break the
promised behavior and uses it to choose an acceptance check. For a retryable order submission,
that can mean losing the reply, retrying, and checking how many orders the customer sees.

## What is installed

    node "$(qh-root)/scripts/qh-doctor.mjs"

`qh-root` is on `PATH` inside a Claude Code session. From another terminal, name the installed
copy: `node ~/.claude/plugins/cache/quality-harness/quality-harness/<version>/scripts/qh-doctor.mjs`.
It reports the root, the version, what ships, whether each home gate is a forwarder or a stale
copy, and how many lint findings fail versus only advise, all measured when it runs.

The installed release includes its precompiled Go core. Hooks verify and run the bundled binary without a startup
download. A missing or damaged bundled binary requires a plugin reinstall. Node remains for the CLI tools.

## The status line

It shows the gates' reading of the session: `QH ✓ checked`, `QH ✗ 3 unverified`,
`QH · nothing edited` or `QH ? could not look`, with the observation's age, and a `CI ✓`, `CI ✗`,
`CI …` or `CI ?` tail for the branch. After it: `↑3` commits ahead of the remote, `↓1` behind it, and `!rev 2` that no
recorded review reaches (both from the branch-state cache; `!rev` only where `host-review` records
reviews, and a hint, not the release's answer), `⧗ check 2m` or `⧗ campaign 5m` while a run holds its
lease for this checkout, and `load 1.52×` when the load average is above the core count, where a
gate's pass is unattributable. The plugin cannot set your `statusLine`. Keep that command
(and any `refreshInterval`), feed the same `$input` to this script, and append its stdout:

    qh=$(node "$(qh-root)/scripts/statusline.mjs" <<< "$input" 2>/dev/null)
    [ -n "$qh" ] && printf '%s\n' "$qh"

It starts at most one cached `git rev-parse`, and never prints an error.

## The stages

| you want to | invoke |
|---|---|
| discover requirements before designing | `/quality-harness:spec-write` |
| record a durable decision | `/quality-harness:adr-write` |
| execute an accepted decision, task by task | `/quality-harness:adr-execute` |
| implement a decided, bounded change | `/quality-harness:execution` |
| find out whether your tests detect anything | `/quality-harness:mutation-audit` |
| review a diff | `/quality-harness:review` |
| get a different-lineage second opinion | `/quality-harness:codex-review` |
| retire or archive a record | `/quality-harness:adr-retire` |
| let the lifecycle route the whole job | `/quality-harness:work` |
| operate the harness itself | `/quality-harness:operating` |
| run every reader over a corpus you do not own | `/quality-harness:corpus-chaos` |

`node "${CLAUDE_PLUGIN_ROOT}/scripts/work-next.mjs"` says which stage is waiting, and why.
`ls "${CLAUDE_PLUGIN_ROOT}/skills"` is the full list.

## The gates

`${CLAUDE_PLUGIN_ROOT}/bin/` holds them. They advise and let the work continue, and they exit
non-zero on a failing finding so CI can read it. `node "$(qh-root)/scripts/qh-doctor.mjs"` shows
which findings fail and which only advise.

Project checks are optional (ADR-130). The session hooks enforce these guards:

- **The reviewer guard (ADR-060).** A role spawned read-only, such as `qh-scope-reviewer`, may not
  edit, commit or push.
- **The ledger guard (ADR-117).** A write into the repository's state directory, where `qh-check`
  and `adr-verify` keep their evidence, is refused when the hook can see it: an Edit, Write or mrw
  write, a shell redirection or `tee` there. Reads pass, and so do the tools' own runs; a program
  that writes the file itself is not seen. `"ledgers": "warn"` turns the refusal into a warning.

The evidence chain rests on two gates:

- `adr-lint` checks a record's shape and refuses a `done` row with no tool-written proof.
- `adr-verify` runs a task's acceptance command and appends the date, commit, exit code and a
  digest of the command; editing the command invalidates earlier entries. `--mutant` breaks the
  code on purpose, re-runs the check, and records whether anything noticed.

No model writes those logs. If a row says `exit 0`, a process exited 0.

At the end of a turn with writes git could not see or a finding about a record, the agent is told in its own
context and its turn continues once so it can act; you are shown the same text (ADR-096). `"turnEnd": "notify"` in
`.quality-harness.json` keeps those findings on your screen only.

Run `qh-check` when you want a recorded result for your project's check. It runs the command declared
as `check` in `.quality-harness.json` (or one inferred from a manifest) and records the machine load
at the start and end of the run.
`qh-check --commit -F -` (or `-m <message>`) checks the staged tree and commits it in one call, and
only on a pass; it refuses a working tree that differs from the index, and a pathspec.

Every gate answers `--version` with the version of the tree it was loaded from. Ask the gate whose
output you are questioning.

## Roles and templates

`${CLAUDE_PLUGIN_ROOT}/agents/` holds named roles (`qh-correctness-reviewer`, `qh-scope-reviewer`,
`qh-synthesis`, `qh-narrow-fixer`), spawned by name. `${CLAUDE_PLUGIN_ROOT}/templates/adr-template.md` is the source of
truth for record structure.

## Start here

1. `/plugin marketplace add D3-lt/quality-harness`, `/plugin install quality-harness@quality-harness`,
   restart, and run `node "$(qh-root)/scripts/qh-doctor.mjs"`.
2. Load `/quality-harness:operating` once.
3. Bring a decision to `/quality-harness:adr-write`, or a change to `/quality-harness:work`.

Walkthroughs, benchmarks and costs: <https://github.com/D3-lt/quality-harness>.
