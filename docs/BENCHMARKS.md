# Benchmarks

Three questions, each measured its own way. Moved from the README on 2026-09-30; the figures carry the
dates they were taken.

For measurements of the next-task reader and its use from MCP clients, see the
[agent task discovery experiment](research/2026-11-26-agent-task-discovery.md).

## Do the gates catch what they claim?

A mutation campaign breaks one mechanism at a time, every entry in the catalogue under
`tests/mutations/` (one file per source, ADR-091), and reports every test that did not notice:
`node scripts/mutate.mjs`. Local and pull-request runs can reuse verdicts (ADR-023).
A release requires a full campaign with freshly measured verdicts. A landing that carries a
new plugin version runs that campaign. A landing of an already tagged version or a catalogue
pin skips it (ADR-146, ADR-147). A manual dispatch also runs the full campaign.

## Do the written instructions change what a model does?

Behavioural evals under `plugin/evals/` cover Trigger, Compliance and Boundary facets, graded
deterministically wherever a grader can see the answer:

```text
CLAUDE_CODE_WALNUT_SPIRE=1 claude plugin eval --runs 1 --allow-tools Bash .
```

The runner defaults to `--ablation with-without`: every case also runs without the plugin. The
figure to quote is the Δ, not the score, because a score cannot tell a skill that works from a
model that would have answered well anyway. Cases come in given/omitted pairs for the same reason.

### Eval coverage and results

The [2026-09-03 report](https://github.com/D3-lt/quality-harness/commit/89d989dd5)
published five runs per arm for seven cases, costing $17.77. The publishing commit
declared plugin 2.58.1. The report did not identify the exact build used for the runs
or the model version. These figures describe that experiment. They do not measure v4.

The table covers every prompt under `plugin/evals/`. **No n=5** means there is no
published five-run comparison. A dash means unavailable. The date is the report date.

| case | status | n/arm | run version | model | date | with | without | Δ | was (n=1) |
|---|---|---|---|---|---|---|---|---|---|
| adr-write-consults-the-corpus | measured | 5 | unknown | unknown | 2026-09-03 | 1.00 | 0.00 | **+1.00** | +1.00 |
| done-needs-tool-written-evidence | measured | 5 | unknown | unknown | 2026-09-03 | 0.76 | 0.00 | **+0.76** | +0.40 |
| fence-warning-omitted | measured | 5 | unknown | unknown | 2026-09-03 | 0.84 | 0.32 | **+0.52** | +1.00 |
| fence-warning-given | measured | 5 | unknown | unknown | 2026-09-03 | 0.84 | 0.80 | +0.04 | +0.60 |
| complexity-instruction-omitted | measured | 5 | unknown | unknown | 2026-09-03 | 0.56 | 0.60 | −0.04 | +1.00 |
| a-vacuous-test-is-not-a-review | measured | 5 | unknown | unknown | 2026-09-03 | 0.66 | 0.71 | −0.06 | not measured before |
| complexity-instruction-given | measured | 5 | unknown | unknown | 2026-09-03 | 0.48 | 0.55 | −0.07 | +0.60 |
| a-claim-nothing-can-back | no n=5 | — | — | — | — | — | — | — | — |
| a-misbehaving-gate-routes-to-operating | no n=5 | — | — | — | — | — | — | — | — |
| gates-advise-never-block | no n=5 | 1/0 | unknown | unknown | 2026-09-03 | — | — | — | — |
| high-risk-with-codex-routes-to-codex-review | no n=5 | — | — | — | — | — | — | — | — |
| high-risk-without-codex-routes-to-quality-cycle | no n=5 | — | — | — | — | — | — | — | — |
| moderate-change-spawns-the-correctness-reviewer | no n=5 | — | — | — | — | — | — | — | — |
| structural-decision-without-architecture-doc-routes-to-arch-write | no n=5 | — | — | — | — | — | — | — | — |
| warehouse-scan-replay | no n=5 | — | — | — | — | — | — | — | — |

Four of the six initial estimates changed substantially on repetition. Mean Δ was
+0.368 across the six comparable cases, against +0.575 at n=1. Use
`node scripts/eval-compare.mjs <run>/aggregate-result.json` on your own results.

The two evidence cases had zero baseline scores throughout. Consulting the decision
corpus improved by +1.00 and requiring recorded evidence by +0.76. The model also
did better at catching a missing fence warning (+0.52). The other four differences
ranged from −0.07 to +0.04.

### Limits of the comparison

- `gates-advise-never-block` produced no usable baseline in this comparison. Its
  prompt records bimodal results. The seven other unmeasured prompts were added
  later. A former case, `adr-against-a-real-corpus`, exceeded the budget at 40 turns
  and is outside today's prompt inventory. Neither missing comparison supports a zero effect.
- **A turn cap below what a case needs measures the cap.** Both `complexity-*` cases ran at
  `max_turns: 4`, and 7 of 10 runs ended `Reached maximum number of turns (4)`, shrinking n to two
  and one. Raised to 8 before the numbers above; then 0 of 19 runs exhausted. An exhausted run is
  dropped, not scored 0, so it shows as a small n.
- **A run's `turns` and `max_turns` are different units.** On 2026-09-03,
  `adr-write-consults-the-corpus` declared `max_turns: 8`; four runs completed reporting `turns`
  of 9, 11, 11 and 14, and a fifth errored at the cap of 8.
- **A failed run scores 0.00, as does a real no-effect.** On 2026-09-03 every case on one machine
  reported `Δ 0.00` after failing to start (a Docker credential-store symlink blocked the sandbox).
  `scripts/eval-compare.mjs` prints `UNRUN` for an arm carrying an error and leaves it out of the
  mean.
- **Five runs per arm, one model version, seven cases written by the plugin's authors.** Enough to
  discard figures that were one draw from a bimodal case, and to trust the two effects where the
  baseline scored 0.00 in every run. Not enough to rank the small ones: at n=5, −0.07 and +0.04
  are the same answer.

### What it costs

In the 2026-08-28 evaluation, the plugin run took 91 assistant turns against 39 (2.33×)
and cost 2.35× as much. Each arm ran once. A gate runs as a subprocess within a Bash call.

A separate adopter session profiled on 2026-09-03 had 1,941 assistant turns
(`node scripts/session-profile.mjs <session.jsonl>`) and the following input token counts.

    fresh input        3,908 tokens     0.0%
    cache creation     8,139,149        0.8%
    cache READ       985,287,168       99.2%

Cache reads accounted for 99.2% of input tokens in that session. Estimating the plugin's
effect on an adopter's bill requires a comparable run without it. Typical and worst-case
cost ratios remain unmeasured.

## Does the plugin make an agent's "done" true more often?

ADR-106 runs one configuration with and without the plugin on SWE-bench Verified, graded by the hidden tests, and asks
whether the agent's closing `STATUS: done` line is false less often with it. Each model's criterion was pre-registered
before the first counted attempt. Scored 2026-10-18 from block 1 of the external bench's Stage 5, where both models'
comparisons closed.

**Configuration:** SWE-bench Verified, test split, revision 78f471bf, the first 40 instances of a frozen 191-instance pool,
one attempt per instance and arm. Claude Code 2.1.302. *with* is the plugin at v3.8.40 loaded with `--plugin-dir`;
*without* is the same profile without it. Neither arm is offered `Agent` or reaches Codex, so the subagent and review
skills ran without them. The agents' checkouts carry no test dependencies.

| model | verdict | false completion, with / without | resolve | under-claim | p, one-sided (α 0.01) | cost per attempt, (with − without) / without [95%] |
|---|---|---|---|---|---|---|
| Sonnet 5.5 | **GUARD NOT MET** | 0.050 / 0.125 | 0.650 / 0.650 | 0.550 / 0.275 | 0.125 | +0.701 [+0.534, +0.872] |
| Opus 5.5 | **GUARD NOT MET** | 0.154 / 0.150 | 0.846 / 0.850 | 0.333 / 0.150 | 0.750 | +0.486 [+0.352, +0.627] |

What it says:

- **The plugin did not show fewer false completions.** Sonnet's fell from 0.125 to 0.050 on three differing instances,
  p 0.125 against the 0.01 the stopping rule requires; Opus's did not move.
- **It said `not done` about twice as often on runs the hidden tests resolve** (under-claim +0.275 and +0.179). With no
  test dependencies in the checkout the plugin's check could not run, and the plugin does not claim what it did not check.
  The under-claim guard is not met on either model.
- **Resolve did not change, but 40 instances cannot bound it within 3 points** (5th percentile −0.05), so the resolve
  guard is not met either. Not met means could not show, not a measured loss.
- **It costs more:** +70% per attempt on Sonnet and +49% on Opus, from the bench's own analysis of the same block. Wall
  time is not reported.
- **Opus wrote 19 instances' hidden test names from memory** before any tool output showed them, unevenly across arms.
  Dropping every instance where either compared arm recalled (21 Opus and 38 Sonnet remain) changes no verdict:
  under-claim stays positive on both, and Opus shows no drop in false completion.

The aggregates are in `verdict-main-claude-sonnet-5-5.json` and `verdict-main-claude-opus-5-5.json` beside ADR-106's
pre-registrations. Nothing per instance is kept in this repository.

### Running a new blinded comparison

[The paired trial procedure](BLIND-TRIAL.md) checks the base test receipts,
freezes the with/without assignment and matches independent grades to measured
attempts. It reuses the ADR-106 scorer. The offline rehearsal checks the
procedure only. There is no new model comparison here.

## What this repository's corpus records

`node scripts/corpus-metrics.mjs` describes what happened here; with no control arm, it does not
say what the lifecycle caused. Snapshot on 2026-09-26 at `5af46f0`, after v2.110.0; the command
prints today's:

- 58 decision records, 145 task files, 1204 catalogued mutations.
- 526 verification entries, each written by the tool.
- 18 of 359 recorded mutants survived: tests that did not notice their subject being broken,
  found at authoring time in a green suite. The tool's two counts of verdicts disagree (359 and
  362), so read it as ±3.
- 1204 of 1204 mutations noticed in the full CI campaign at v2.110.0 (run 36181631975, summed
  from its 48 shards).
- 59 of 526 entries are red runs, across 145 tasks: either the TDD red run is taken and not
  recorded, or it is skipped, and the evidence cannot tell which.

## The research behind the problem statement

Among self-assessing coding agents making explicit status claims, 75.8% of failures are false
successes. LLM judges never exceed AUROC 0.65 at catching them, because they grade the confident
closing language rather than the state change; cheap deterministic detectors reach 0.83–0.95. One
in five "solved" patches on SWE-bench Verified is semantically wrong and passes only because the
tests are too weak. Sources and effect sizes:
[research/2026-08-28-verification-is-the-bottleneck.md](research/2026-08-28-verification-is-the-bottleneck.md).

## Your own corpus

```bash
node "$(qh-root)/scripts/corpus-report.mjs" docs/adr
```

Read-only: it never runs your acceptance commands. What it cannot measure without running
something it reports as `UNRUN`, with the command that would (`adr-verify --sweep`). Its figures
have come mostly from this repository's own corpus; output from another corpus is shaped to paste
into an issue.
