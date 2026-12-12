// Package lint implements adr-lint for the standalone and bundled commands, including the
// flag, `--batch LIST`, that lints many records in one process.
//
// Shape of a run (CQRS; docs/port/concurrency.md):
//
//	query side    read models built once, then only read by the N workers, passed as values, no lock after build:
//	              the file cache (cachedEnv: read, stat, listing), the tracked index (corpus.Corpus.Tracked), the
//	              record index (per corpus directory, built in parallel, one read per .md), the cross-record
//	              cycle result (per corpus directory, one build), the gate identity. A worker never mutates them.
//	command side  a worker never writes stdout, a file or shared state. It returns one command per record
//	              (record key, its lines in Python's order, its exit code, its advice for the survival note) on a
//	              channel to ONE writer goroutine, which owns stdout and the survival note and releases the
//	              commands in key order, so the bytes equal Python's whatever order the workers finish in.
//	inside a record  findings are collected with report.Findings: Fork per worker, Merge in task_order only.
//
// The eight mutable globals of concurrency.md are fields: UNLISTED_DIRECTORIES, the basename index, the lru
// caches, withdrawn_tasks, the shared collector, the protected depth, argv and print are a field of the run,
// of the read models or of the writer; the package declares no variable that a worker writes.
// The CLI reads a single record or a batch. Both use the same checks and verdict writer.
package lint
