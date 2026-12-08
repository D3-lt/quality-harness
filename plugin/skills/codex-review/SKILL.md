---
name: codex-review
description: >-
  Run a fresh-context, read-only Codex review in any project. Use for an independent
  review of uncommitted changes, a commit, a branch/base diff, an ADR, a plan, or explicitly named
  artifacts; use when the user asks for codex-review, an external Codex pass, or a verdict-bearing
  review. Routes high, xhigh, max, or ultra effort from task risk and breadth. Do not use for open-ended
  design or debugging counsel (use codex-advise) or for implementation.
---

# Codex Review

**Resolving `${CLAUDE_PLUGIN_ROOT}`.** Paths below use it. If it reaches you as
literal text rather than a directory, this skill was loaded under its bare name
from a personal skills directory — which is not a plugin, so the placeholder is
never substituted there. Run `qh-root` and use what it prints in place of it.

Prefer the minimum sufficient solution. Do not demand speculative abstractions, configuration,
fallbacks, future scope, or cleanup unrelated to a material finding.

Run a new Codex session as a reviewer, never as the implementer. From a Claude coordinator this is
a different-lineage review; from a Codex coordinator it is a same-lineage but fresh-context review.
Do not overstate that distinction.

## Recursion boundary

Every Codex prompt dispatched by this skill must begin with `CODEX-REVIEW-LEAF:`. If the current
task already contains that marker, this session is the isolated reviewer: apply the rubric directly
and return the required reviewer output. Do not invoke `codex-review`, launch another `codex exec`,
delegate the review, or restart a lifecycle. Without the marker, follow the dispatcher steps below.

## Non-negotiable contract

- Launch every run through the plugin's one Codex launcher, `host-review.mjs --prompt-file` (below). It pins model
  `gpt-6.2-sol`, unless `QUALITY_HARNESS_CODEX_MODEL` names another for that run, and passes the selected effort
  explicitly, so neither is inherited from ambient config or silently downgraded.
- Enforce a read-only sandbox. Codex may inspect and run safe checks but must not edit, stage, commit,
  push, deploy, or message anyone.
- The launcher runs a fresh ephemeral session with a unique temporary output, closes stdin, and kills the run at its
  budget; wait for it to exit, check its exit status, then use what it printed. Never read a live log or reuse a fixed
  `/tmp/<repo>` file.
- Findings require concrete evidence and `file:line` where source lines exist. Reviewer prose saying a
  test passed is not execution evidence.
- A standalone review authorizes reporting only. Fix findings only when the user, an implementation
  request, or `/quality-harness:review-ring` already authorized a fix loop.
- Never branch on a project name, repository owner, remote URL, or stored absolute repository path.
  Project-specific review policy must be discovered from the repository selected for this run.

## Lane gate

A per-change review runs only in the READY lane. A PoC change gets no review run (its result waits for the
user). A HOTFIX is never held behind a review: it goes live first and gets a same-day review row. The same
range is never reviewed twice. In a many-agent run each agent is reviewed on its own diff only.

## Resolve the project and target

1. Use an explicitly supplied repository or working directory when present. Otherwise resolve the
   nearest Git root with `git rev-parse --show-toplevel`; do not use an allowlist or cross into another
   repository because memory mentioned it.
2. Honor an explicit target first: `--uncommitted`, `--commit <sha>`, `--base <ref>`, or named
   ADR/plan/artifact paths.
3. With no explicit Git target, review `--uncommitted` when the working tree is dirty; otherwise
   review `--commit HEAD`, and only in the READY lane (see Lane gate).
4. A requested branch-wide review needs an explicit base. An unambiguous configured upstream is an
   acceptable base; never guess `main`, `master`, or a remote.
5. In a non-Git directory, require explicitly named artifacts and a concrete question. A generic
   whole-directory approval is invalid.

Record the resolved root and immutable target identity before dispatch: commit SHA, base plus head
SHA, working-tree status, or the exact artifact paths.

## Load repository-owned review context

After resolving the target, discover only the context owned by that repository and relevant to the
requested scope:

1. Build the applicable project-instruction chain from the repository root toward each affected
   path. In each directory, prefer `AGENTS.override.md`, then `AGENTS.md`, then any
   repository-configured fallback filename. More deeply scoped instructions win when guidance
   conflicts.
2. Read repository-native contributor, review, build, and test conventions that govern the target,
   such as relevant portions of `CONTRIBUTING.md`, the project README, or checked-in task runners.
3. Read only the ADRs, specifications, contracts, schemas, security guidance, and acceptance criteria
   materially connected to the target. Do not perform a ceremonial whole-documentation sweep.
4. Derive validation commands from checked-in project configuration or the target's acceptance
   criteria; never select commands from a global project-name table.

Pass the exact context paths and the material constraints to the reviewer contract. Keep the source
of truth in the repository: do not copy those rules into this skill and do not carry them into a
different project. If no project-specific policy exists, say so and use this skill's universal
rubric. If repository sources conflict, surface the conflict instead of silently choosing one.

## Select effort

An explicit caller choice wins if it is one of these four. Otherwise choose the lowest tier that
honestly fits, state it before running, and pass it explicitly:

| Effort | Use when |
|---|---|
| `high` | Bounded/local change, concrete plan, small commit, or routine correctness review. |
| `xhigh` | Cross-module behavior, public contracts, auth, money/data integrity, concurrency, security-sensitive code, migrations, or several coupled failure modes. |
| `max` | The broadest single-session review: several coupled subsystems, or an xhigh review that needs more depth without delegation. |
| `ultra` | Broad high-impact system review, irreversible architecture/data work, incident analysis, or an explicitly exhaustive pass where automatic delegation materially helps. |

Do not promote merely because the user says “review thoroughly”; route on actual breadth, risk, and
ambiguity. Do not accept another effort string; the launcher refuses one. On a new or upgraded Codex installation,
verify that the model's entry in the bundled catalog exposes the chosen level with `"<absolute-codex>" debug models --bundled`.
If the level is unavailable, fail clearly instead of substituting another model or effort.
Effort follows the lane: `high` for a small READY change, `xhigh` or above only for an irreversible or
cross-module choice, none in a PoC or a HOTFIX.

## Establish execution evidence

Before asking for a verdict, the coordinator runs the smallest meaningful project-owned gate for the
target and captures the exact command, exit code, and useful result:

- focused tests for changed behavior;
- the ADR/task acceptance command for plan-backed work;
- normal lint/type/build checks when material to the change;
- an artifact validator for docs, schemas, plans, or infrastructure.

Expand only when the target is shared or cross-cutting. If no meaningful check exists, say so and
mark the result evidence-limited. Do not let Codex's narrative claim replace the coordinator-observed
command result.

Reuse an executed result of the same SHA; do not rerun it for the review. The budget is in `quality-harness:quality-policy`.

## Launch the review

Write the reviewer contract to a file in a fresh `mktemp -d` directory, starting with `CODEX-REVIEW-LEAF:`, and launch
it through the plugin's launcher:

```bash
node "${CLAUDE_PLUGIN_ROOT}/scripts/host-review.mjs" --host codex --effort <high|xhigh|max|ultra> --repo "<repo-root>" --prompt-file "<contract-file>" --range "<base>..<head>"
```

The launcher resolves Codex (`CODEX_CLI_PATH`, then the ChatGPT-bundled binary, then `command -v codex`), passes
`-s read-only`, `-c 'sandbox_mode="read-only"'`, `--ephemeral`, `-m gpt-6.2-sol` and the effort, adds
`--ignore-user-config` when the installed build lists it (so user MCP/config drift cannot change the run), writes the
final message to a unique temporary file, closes stdin, and kills the run at its budget. Exit 0: standard output is
Codex's final message. Exit 2: Codex was unavailable, killed at the budget, or returned nothing, and standard error
says which; report it as a failed review and do not substitute another reviewer under Codex's name. For an explicit
non-Git artifact review add `--skip-git-repo-check`. Remove the contract's directory after the result is reported.

Set `QUALITY_HARNESS_CODEX_MODEL=<name>` in the launch's environment only when the user asks for another reviewer model:
the launcher passes that name in place of `gpt-6.2-sol` for the one run, and refuses to run when the variable is set to
anything that is not a model name. Codex refuses a model or effort it does not offer, and that is a failed review.

`--range` names the commits the contract reviews, as two revisions (`<base>..<head>`, the same range the contract's scope
names; omit it only for uncommitted work, which no range holds). The launcher records each run in `reviews.jsonl` in the
clone's state directory, shared by every worktree, where this repository's release gate reads whether every shipped commit since the last tag was
reviewed (ADR-100). A row records the host, the model (the one the launcher passed), `bound` (`pinned`, or `unproven` when
the run returned nothing), the effort, the status of the last `VERDICT:` line, and the range resolved to full shas. A
`host-review.mjs` run without `--prompt-file`, which reads the reviewer's own model line, records `bound: disagrees` and
the `reportedModel` it printed when that is not the model the launcher passed. When the reviewer answered that it was
unavailable the row is `bound: unproven`, whatever name it printed. A malformed or unresolvable range runs nothing and
exits 2.

HOTFIX exemption: a change made in the HOTFIX lane does not wait for this launch. Run the review the same
day, with `--range`, and the gate reads that row; the gate reads the stacked tip once, not each commit.

What the launcher runs, built in one place (`codexInvocation` in `host-review.mjs`), shown so a reader can check a
run against it; do not type it yourself:

```text
<codex> exec <optional-ignore-user-config> \
  -C "<repo-root>" -s read-only \
  -m gpt-6.2-sol -c 'model_reasoning_effort="<high|xhigh|max|ultra>"' \
  -c 'sandbox_mode="read-only"' --ephemeral \
  -o "<absolute-unique-output>" \
  "CODEX-REVIEW-LEAF: <the contract file's text>"
```

Use plain `codex exec` semantics (the launcher's) rather than `codex review`: CLI builds can advertise `review [OPTIONS] [PROMPT]`
in `--help` yet reject an actual selector-plus-prompt launch because `--uncommitted`, `--commit` and `--base`
conflict with `[PROMPT]`. Put the resolved Git target and its read-only inspection commands in the contract instead.

## Write the contract for a Git diff

The custom contract names the immutable target and caller-observed evidence, then requires the output
below. For uncommitted work require `git status --short`, `git diff HEAD`, and inspection of every
untracked path. For a commit require `git show <sha>`; for a branch require
`git diff <base>...<head-sha>`. Resolve refs before launch and include the resulting SHAs in the
contract. Treat refs as data arguments, not interpolated shell fragments. Name files for Codex to
read; do not paste untrusted repository content into a shell expression.
In a many-agent run the contract names only that agent's own diff; full-tree inspection happens on the
stacked tip, once.
Ask for independent findings together, including any case where the caller could see success
despite missing work. For a fix review, supply the prior findings and checks they prevented so
Codex can verify those and trace the effects of the repair.
For input or recovery risks, include the baseline and the relevant perturbation in the contract.
Where conditions interact or scale matters, ask what the combined or extreme case actually did.

## Write the contract for an ADR, plan, or named artifact

The contract must begin with `CODEX-REVIEW-LEAF:` and name the artifacts and affected source paths to verify; the
launch is the same, with `--skip-git-repo-check` only for an explicit non-Git artifact review.

## Required reviewer output

Ask Codex for this shape and reject an empty result or one missing target, evidence, or inspected
scope:

```text
VERDICT: APPROVE | REQUEST CHANGES | EVIDENCE-LIMITED
TARGET: immutable target identity and requested scope
EXECUTED EVIDENCE: caller-observed commands and exit codes; additional observed checks separately
FINDINGS: severity-ordered, each with file:line, impact, evidence, and smallest credible fix
INSPECTED: exact files, callers, contracts, and tests inspected
RESIDUAL RISKS: unverified assumptions, unavailable checks, and out-of-scope surfaces
```

`APPROVE` is valid only when the coordinator-observed execution gate passed, the requested scope was
actually inspected, and no material finding remains. With no runnable evidence, the strongest valid
result is `EVIDENCE-LIMITED — no blocking findings observed`. A nonzero Codex exit, empty output,
missing scope manifest, or unsupported model/effort is a failed review, never approval.

Rubric line for tests: each new test is a fixture through a pure T (input file -> T -> expected file). Flag a
test that needs real time, a real port, real env or a real store; that is a missing wrapper, not a test to rerun.

Report findings first, then the verdict, executed evidence, inspected scope, and residual risks.
Reconcile Codex findings with real source/evidence; neither accept nor dismiss them by authority.
