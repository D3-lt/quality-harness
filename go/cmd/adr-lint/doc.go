// Command adr-lint is the Go port of plugin/bin/adr-lint: Python's argv and exit codes, plus one Go-only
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
//
// Ported here: flags, directory and not-recognised branches, strictFrom, tasks directory choice, task stems,
// look-alike names, README check, contract table, duplicate number, pointers, cross-record cycles, verdict,
// survival note. Not ported in the packages yet (each marked "TODO <package>" where it would go): check_adr,
// check_task and everything that needs its info dicts (DAG, evidence block, file collisions, spec coverage),
// check_enforcement (needs the testlookup adapter), check_readme_row_widths, check_reachability_consistency,
// --lock-drift, implementation_paths, record_id (ADR-063).
package main
