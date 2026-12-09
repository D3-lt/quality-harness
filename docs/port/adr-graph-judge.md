# adr graph judge: contract and example prompt (deferred)

The judge is an optional LLM pass over `adr graph candidates` output. It gives an opinion on one pair at a time, never
a verdict: its answer is advice beside the structural findings, and no gate reads it.

## Input: one element of `adr graph candidates`

```json
{
 "a": "ADR-096/T2",
 "b": "ADR-111/T3",
 "shared": [
  {"kind": "test", "nodes": ["tests/turn-end-delivery.test.mjs::a Stop with unchecked work gives the agent the finding and the user a headline"], "count": 1},
  {"kind": "file", "nodes": ["plugin/scripts/qh-hook.mjs"], "count": 3}
 ]
}
```

`kind` is one of test, symbol, spec, file, governs; `nodes` lists at most 5 and `count` the whole number. A pair of
records (`governs`) names records, not tasks.

## Output: one JSON object per pair

```json
{"a": "ADR-096/T2", "b": "ADR-111/T3", "opinion": "contradict|compatible|unclear", "why": "one sentence", "cite": ["path:line", "path:line"]}
```

`cite` names the lines the opinion rests on; an opinion with no cite is `unclear`.

## Example prompt

```
You read two tasks of an ADR corpus that touch the same thing. Read both task files whole, then the shared nodes
named below. Say whether what one task requires contradicts what the other requires: a test one says must pass and
the other retires, an invariant one keeps and the other breaks, a behaviour of one symbol both specify differently.
Sharing a file is not a contradiction. Answer with one JSON object: a, b, opinion (contradict, compatible or unclear),
why (one sentence), cite (the path:line of each claim). If you could not read a file, the opinion is unclear.

Pair: {pair JSON}
Task A: {path of a}
Task B: {path of b}
```
