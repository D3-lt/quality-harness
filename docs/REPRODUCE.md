# Reproduce one committed Verification Log claim

Use `adr-verify --reproduce` to check whether a committed task's current
Acceptance still passes on another machine. This performs a new run at the
checked-out commit. It cannot establish who wrote a historical row or whether
the original run happened. Local receipts and the [ADR-117 rules](adr/ADR-117-the-evidence-is-written-only-by-its-tools.md)
stay unchanged.

## Before running

Review the commit, its Acceptance command and everything that command calls.
Use a trusted, disposable clone with the required tools and **no secrets**.
The fence runs as Bash with the runner's permissions and environment. It can
read or write files and use the network. The verifier does not sandbox the
fence. Never run this automatically on untrusted contributions.

From the root of the clone, check out the commit you intend to verify. Install
any dependencies without changing tracked files or leaving untracked files.
Run the installed command with one repository-relative task path. Replace
the example path with the task you reviewed.

```sh
adr-verify --reproduce docs/adr/ADR-003-test/tasks/T1-check.md
```

In a trusted CI job, pin the checkout to the reviewed commit and use an
explicit list of tasks. Save stdout as a job artifact **outside** the checkout
and retain the command's exit status. A report redirected into the checkout
creates an untracked file before the check even starts.

## Review a push in trusted CI

After reviewing the **entire** range, approve the exact head for an isolated
job. Use a pinned verifier from outside the checkout. The following example
needs Bash, Git and jq. Set `BASE` and `HEAD_SHA` to the full reviewed commit
IDs. Set `REPORTS` to a new absolute directory outside the clone. Retain
that directory even on failure. Never source these settings from the patch.

```bash
set -euo pipefail
: "${BASE:?}" "${HEAD_SHA:?}" "${REPORTS:?}"
[[ $(git rev-parse --verify HEAD) == "$HEAD_SHA" ]]
[[ $(git rev-parse --verify --end-of-options "$BASE^{commit}") == "$BASE" ]]
mkdir "$REPORTS"
git diff --no-renames --name-only -z --diff-filter=AMT "$BASE" "$HEAD_SHA" \
  -- ':(glob,icase)docs/adr/**/tasks/*.md' \
     ':(glob,icase,exclude)docs/adr/**/tasks/README.md' > "$REPORTS/tasks"
n=0
rc=0
while IFS= read -r -d '' task; do
  n=$((n + 1))
  result="$REPORTS/$n.json"
  if qh ci adr-verify --reproduce "$task" > "$result" &&
    jq -se --arg head "$HEAD_SHA" --arg task "$task" \
      'length == 1 and (.[0] | .outcome == "reproduced" and .exit == 0
       and .head == $head and .task == $task)' "$result"; then
    continue
  fi
  printf 'Could not reproduce %s\n' "$task" >&2
  rc=1
done < "$REPORTS/tasks"
if (( n == 0 )); then echo 'No changed tasks' >&2; exit 3; fi
exit "$rc"
```

This checks added, modified, renamed-in and type-changed Markdown files in
the live `docs/adr/**/tasks/` layout, excluding README indexes. Adapt the pathspec if your project
stores tasks elsewhere. Deleted tasks have no current claim to check. A
missing row, a human-only task or an unavailable dependency fails this
job and requires inspection. Exit 3 means the range had no matching tasks.
For tasks with side effects, use one disposable checkout per task.

## Reading the report

| Exit | JSON `outcome` | Meaning |
| --- | --- | --- |
| 0 | `reproduced` | The selected claim passed again on this checkout. |
| 1 | `failed` | The command failed or the runner reported zero tests. |
| 2 | — | Invalid usage. Supply just `--reproduce` and one task path. |
| 4 | `unproven` | The verifier could not establish the inputs or finish the run. Check `reason`. |

Read the command status **and** the report. Require a zero status, a single
`reproduced` report and the expected `head` and `task`. A missing or malformed
report is inconclusive. The child process's `exit` can be zero even when the
checkout changed. It is `null` if no numeric status was observed. Child stdout
and stderr stay out of the report.

To compare runs, match the full commit ID (`head`), repository-relative `task`,
and the three SHA-256 digests.

* `task_sha256` covers the raw Git blob at that commit and path.
* `acceptance_sha256` covers the full normalized Acceptance command, including
  every line. This is the digest used by ordinary `adr-verify`.
* `row_sha256` covers the last matching exit-0 Verification Log row in file
  order, excluding its line ending. Only a valid row with the current digest
  qualifies. Human sign-offs, lock snapshots and fenced examples are skipped.

An early refusal can omit identifiers the verifier could not establish.
The report is unsigned. Preserve the job and commit it came from or rerun it
yourself before relying on its contents.

## Limits

The verifier checks Git's view of the checkout, HEAD and the task before and
after execution. It accepts checkout line-ending conversion. Use a complete
working tree without Git repository overrides, sparse paths or hidden index
entries such as `assume-unchanged`.
Populate and inspect any required submodules separately. The verifier checks
Git’s view of the parent tree and does not inspect each submodule’s index.
A dirty checkout, unreadable task, missing current claim, timeout or unfinished
subprocess leaves the result unproven. The normal fence timeout applies.
Ignored files, environment variables, services and transient changes between
observations remain outside that comparison. Discard the clone after the run.

This command leaves the logs and receipts alone. A trusted task can still
change them itself. For a directory-wide survey, use `adr-verify --sweep`.
