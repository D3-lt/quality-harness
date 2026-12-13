# Project settings for ADR execution

Read `.quality-harness.json` at the repository root. These keys are optional.

| Key | Example | Effect |
|---|---|---|
| `strictFrom` | `"ADR-0012"` | Earlier records receive content advice. Evidence for a task marked done is still mandatory. Look for `[strictFrom]` in the verdict. |
| `fenceTimeout` | `3600` | Bound the Acceptance fence in seconds. The default is 1,800. A positive `QUALITY_HARNESS_FENCE_TIMEOUT` overrides the file for one run. Invalid values produce a diagnostic. |
| `check` | `"go test ./..."` | Use a project command before manifest inference. Supply a nonempty string in POSIX shell syntax. |

`qh-check` uses `/bin/sh` on POSIX and Git Bash on Windows. Set
`CLAUDE_CODE_GIT_BASH_PATH` for a specific Git Bash installation.

## Background verification

For a long fence, run `adr-verify <task.md> --background` once. The command
prints a run id and log path. Watch the log for `BACKGROUND run <id> ended: exit N`.
Then inspect the Verification Log entry and receipt. The launch alone proves nothing.

Keep HEAD and tracked files unchanged during the run. A moved tree makes a successful
command UNPROVEN. A timeout records TIMED OUT with exit 124. A second background run
for the same task reports the active run id. Only `--steps` and `--cwd` combine with
`--background`.
