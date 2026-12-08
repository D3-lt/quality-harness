// Package checksio holds the adr-lint checks that need git or files.
//
// Words first (docs/port/00-index.md section 6 step 7; sources plugin/bin/adr-lint and plugin/lib/record.py):
//
//	a check is a function In -> Out. Everything it needs from outside (git, a file, a directory,
//	the environment) it asks of corpus.Env through a World; it prints nothing and holds no clock.
//	Findings go into the collector the caller passes (report.Findings), in the order Python appends.
//	"Could not look" stays different from "looked and found nothing": git silent is a nil answer,
//	never an empty one (ADR-005).
//
// Ported: CheckReceipts (adr-lint 2825), CheckVerification (2873), CheckTestLock + LockFindings
// (3097, record.py 4298), CheckMutationEvidence with TaskNeedsMutant and TaskLane (3329, 2780, 2791;
// docs/port/semantics.md), CheckPointers (4923), CheckEnforcement (4298), CheckCrossRecordCycles (2363),
// CheckTestsExist (5196) and CheckPermanentFileCitation (881, the file citations of
// check_permanent_disposition).
//
// Ports for what other packages will own. The test-name and test-body lookup (testlookup: Go, Python,
// JS lexer, PHP, Rust, Swift) is the TestLookup interface; the record definition (recognised_as_record,
// record_files) is the Records interface. Tests give them replays of Python's own answers. The private
// copies of grammar and text helpers are marked "TODO grammar" / "TODO textx" / "TODO testlookup" /
// "TODO record"; main replaces them.
//
// Invariants. Output equals Python's for the same tree (testdata/gen.py runs the Python checks over
// docs/adr and over hostile variants; the tests run these functions through corpus.Real and compare).
// No file here imports os or os/exec: TestNoDirectOutsideCalls counts them down to 0.
package checksio
