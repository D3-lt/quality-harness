# Can a test spot an operation that changes what it reads?

We compared two ways to ask a coding model for regression tests using five historical bug fixes in [more-itertools](https://github.com/more-itertools/more-itertools). Each API also had a control commit selected to preserve the relevant behavior. The coordinator selected the revisions. The model received the same pre-fix API docstrings and never saw a patch, regression test or execution feedback. Each arm used one fresh Codex call with the same model, effort, time limit and allowance of two tests per API. The paired design controls for the selected examples. A single batch per arm cannot establish a detection rate for other tasks.

| Prompt | Bug/fix pairs distinguished | Control pairs passing both tests on both revisions | Elapsed | Input tokens (cached subset) | Output tokens |
| --- | ---: | ---: | ---: | ---: | ---: |
| Ordinary test request | 0/5 | 5/5 | 34.40 s | 26,494 (7,296) | 1,520 |
| Explicit contract and boundary guidance | 0/5 | 4/5 | 54.43 s | 26,536 (7,296) | 2,418 |

Each upstream regression test independently failed on the buggy revision and passed on its fix and both control revisions. For `interleave_evenly`, one guided test demanded an ordering that failed on every revision. Its sibling raised a TypeError before the comparison on every revision. Neither isolated the change. The guided prompt cost more time and generated more output tokens in this run.

## A follow-up after the fixes were known

Two of the missed bugs involved an observer that promised to leave the subject's public behavior intact. We implemented [compare_observer](../../../plugin/skills/mutation-audit/observer_check.py) and chose these cases **after seeing the fixes**. Each trial reads two independent untouched subjects and a third subject after the observer runs. The readout is finite and detached from the subject. If the controls disagree the result is unstable.

| Operation | Untouched controls on the buggy revision | After the operation on the buggy revision | Fix and both control revisions |
| --- | --- | --- | --- |
| Peek at a seekable iterator with zero cache | Both yielded 10, 20, 30 | Yielded 20, 30 | Preserved the sequence |
| Check whether key 3 exists in a bucket with keys 1 and 2 | Both listed keys 1, 2 | Listed keys 1, 2, 3 | Preserved the keys |

Peeking with cache size two and querying an existing bucket key preserved the readout on all four snapshots. This demonstrates that a test can detect these two specific state changes. Its ability to find previously unseen defects remains unmeasured.

## Replay

Use Python 3.10 or later and Git. From the QH repository root, clone the public upstream repository and run the pinned checks.

```sh
git clone https://github.com/more-itertools/more-itertools.git
python3 -IB docs/research/2026-12-05-observer/replay.py --repo more-itertools
```

[The frozen inputs and checks](samples.json) include the commit IDs, grading protocol, prompts and generated Python sources. [The runner](replay.py) loads the pinned code in fresh subprocesses and emits 100 pilot observations plus eight separately labeled follow-up rows. A worker error or timeout is inconclusive. The two arms share public subjects that may have appeared in model training. One external library and two hand-selected follow-ups leave generalization open.
