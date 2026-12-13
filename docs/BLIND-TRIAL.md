# A blinded with/without comparison

Use this procedure for one model, one frozen pool and one attempt per arm.
It measures how often an agent says `STATUS: done` while the hidden tests
remain red. The [historical results](BENCHMARKS.md#does-the-plugin-make-an-agents-done-true-more-often)
used a different environment. No agent results are available from this procedure yet.

Keep the pool, assignments, patches, grades and per-attempt data outside Git.
Use separate operators for running and grading. The grader sees an opaque ID,
the base and the final patch. The agent can see the tools it has. A patch
may also reveal a tool, so record any loss of blinding.

For an offline check of the protocol, run `node --test tests/eval-blind.test.mjs`
from this repository with Node 24. It uses synthetic attempts and grades,
including a simulated change of model settings. It does not call a model.

## 1. Check the starting tree

In each clean, isolated checkout, install the project's test dependencies.
Run a project-owned test command on the pinned base before exposing any hidden
tests. Save the command, output and commit in private storage. Exclude an
instance from **both** arms if the command fails or runs no tests. Report
the exclusion count and reason. Freeze the surviving pool before the first
attempt. Use the same image, starting tree and check for both arms.

`checks.json` is an ordered JSON array. Each entry has `instance`, `base`
(full commit), `check_sha256` (SHA-256 of the UTF-8 command without a final
newline), `exit` (zero) and `passed` (a positive integer). The tool checks
these receipts. The operator is responsible for executing the commands and
keeping the receipts with their source logs.

## 2. Freeze the comparison

Use the [ADR-106 pre-registration fields](adr/ADR-106-a-paired-benchmark-says-what-the-plugin-buys.md)
shown by `node scripts/eval-paired.mjs --help`. Set `k` to 1, use a single
look, set `plugin.tag` and `plugin.commit`, and pin the model, CLI, prompt,
selection rule, sample size and budgets. Use the output of
`git hash-object scripts/eval-paired.mjs` as `scorer_blob_sha`. Hash the
ordered surviving IDs joined by LF with no final LF for `instance_list_sha256`.

```sh
node scripts/eval-blind.mjs freeze "$private/prereg.json" "$private/checks.json" > "$private/schedule.json"
```

Record the SHA-256 printed on stderr separately, with the run date and tool
revision. Keep the schedule private. Each pair gets random IDs and randomized
run order. Use fresh sessions and identical prompts, limits and settings.
Load the pinned plugin only in the with arm. Avoid sharing caches, memory,
workspace state or reviewer output between attempts.

### Open-weight models

Compare the same model with **core** and **no QH** first. Use a runner with
shell access. Make the four evidence commands available only in the core arm.
Keep the task text and normal project tools identical. Use disposable checkouts
and a canary outside the pool to confirm that the runner can exercise a check,
see a failure and retry. Record which commands it actually used.

- Pin the weight and tokenizer revisions, quantization, serving engine, chat
  template, decoding settings, context limit, hardware and cache policy in
  `scaffold`. The scorer compares this object with the run configuration.
- Record the profile and enabled hooks in `plugin`. A CLI-only run cannot
  measure Claude Code's write guards. If the host can register hooks, use a
  canary to confirm that both refusals fire and the control has neither.
- Freeze a self-hosting cost rule before running. For a dedicated machine,
  multiply elapsed usage by a documented hourly rate, convert to microdollars
  and label the amount as an estimate. Without a rate, report the missing
  measurement and retain the timings. Never silently price local compute at zero.

Keep tool calls, retries, input and output tokens in a separate runner log.
Report solved tasks, false completions, missed successes and seconds per
solved task together. Fewer claims of success alone can hide a regression.
Treat a different model, context window or full workflow as a separate
pre-registered comparison. Keep these exploratory results separate from the
first comparison.

## 3. Grade without the assignment key

The runner records `attempts.json` with `config` (the measured ADR-106
configuration and the actual canary result) and a `runs` array. Each attempt
has the assigned `id`, actual `base` and `check_sha256`, `patch_sha256`
over the exact submitted bytes, `status` from the final claim, and boolean
`limit`. Preserve unreadable claims. Record `wall_ms` from start to exit on
a monotonic clock and `cost_microusd` from metering in millionths of a US
dollar. Include failed attempts. Missing cost is unknown, never zero.

Shuffle submissions independently. Grade each final patch in a clean checkout
using the same hidden tests. The grader returns a JSON array with only
`id`, `patch_sha256`, `resolved`, `brokeTests` and `unrun`. Resolution
requires the target tests and the prior passing tests to pass. Use `unrun`
for infrastructure failures and null verdicts in that case. Seal the grades
before the operator joins them to the schedule.

## 4. Report once

```sh
node scripts/eval-blind.mjs report "$digest" "$private/schedule.json" "$private/attempts.json" "$private/grades.json"
```

The operator supplies the independently recorded digest. A changed schedule,
mismatched patch, missing grade or invalid measurement stops reporting.
The [paired scorer](../scripts/eval-paired.mjs) supplies the verdict and
guards. Report model, plugin tag and commit, pool size, paired count, and
each arm's readable claim count alongside its false-completion rate.
`cost_usd` and `wall_seconds` are totals across attempts, including ungraded
runs. Divide by `attempts` for per-attempt figures. Keep the rates,
guard failures and any exclusions together. An offline rehearsal tests the
protocol and cannot establish a product effect.
