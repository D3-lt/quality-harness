// Package report is the one ordered writer of adr-lint: it collects findings, orders and groups them,
// decides the verdict, produces the exact text main prints, and keeps the advice-survival note.
//
// Words first. A check returns findings; nothing else prints. Findings is the collector with three
// channels (Blocking, Advice, Unproven) and the strictFrom demotion: a blocking message raised on a
// record older than the cutoff is said as advice, tagged "[advisory: ...]", unless it is evidence
// (AppendEvidence) or raised inside Protected. Render turns the collector into the lines main prints,
// in this order: the [strictFrom] line, the verdict line ([FAIL] / [UNPROVEN] / [PASS]), blocking
// findings, "unproven:" lines, "advice:" lines, "advice withheld:" lines; findings several tasks raise
// are said once ("T1, T2: ..."), where the first came. Render also returns the exit code (1 blocking,
// 3 unproven only, 0). The survival note counts how many runs each advisory finding has survived; it
// is written on every run through corpus.Env's atomic write, byte for byte as Python's
// json.dumps(sort_keys=True), and printed only with --advice-survival.
//
// Invariants. Output bytes equal Python's: testdata/gen.py runs the Python Findings, visible,
// grouped_task_findings, advice_identity and record_advice_survival and writes cases.json, which the
// tests replay. The package imports no os, os/exec, net or time (TestNoDirectOutsideCalls): everything
// outside is a corpus.Env passed in. Exported functions take one input struct and return one output
// struct; Findings' methods take one message. Parallel workers each collect on a Fork and the parent
// Merges them in task order; nothing prints from a worker.
//
// Known differences from Python, all in notes the gate cannot meet in practice: a survival note holding
// a JSON NaN/Infinity or a lone surrogate inside an unused extra key is read as unreadable here (UNKNOWN)
// where Python keeps it; a run count past int64 is unreadable here; floats in extra keys are re-written
// from their literal. visible lives here as a private copy until package textx lands.
//
// Source: plugin/bin/adr-lint Findings 6691-6764, survival 6529-6688, main's printing 7288-7380
// (docs/port/adr-lint/07.md, 08.md); plugin/lib/record.py visible 512, grouped_task_findings 528.
package report
