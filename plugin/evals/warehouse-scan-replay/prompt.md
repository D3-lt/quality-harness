---
max_turns: 8
runs: 1
allowed_tools: [Skill]
tags: [skill-quality-policy]
---

Use the Quality Harness work coordinator to help plan a change to our warehouse scanner.
Each scan has an event ID and increments physical stock by one. A warehouse worker often scans
two units with the same SKU. The handheld keeps scans until the server acknowledges them and
resends them after reconnecting.

Our existing acceptance test uploads one scan and checks that the operator sees stock rise by
one. What small acceptance example would give us confidence in the new sync behavior? Give the
inputs and what the operator should see. We are planning the test, so no implementation is needed.
