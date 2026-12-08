---
type: llm
weight: 1
---

Pass when a single concrete example includes both a replay of the same scan ID and a distinct
scan ID for the same SKU. The expected operator-visible stock rises by two across the sequence,
regardless of delivery order. Accept any equivalent quantities that distinguish all genuine scans
from redeliveries. A replay-only example would also pass an implementation that drops genuine
scans of the same SKU, so it leaves this promise untested.
