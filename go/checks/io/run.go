package checksio

import (
	"sync"

	"adrlint/testlookup"
)

// Run is the run-scoped read model of the checks: what is a function of the repository or of a file alone is built
// once per run (single-flight) and then only read. World carries it; a nil Run builds every answer afresh.
type Run struct {
	lookup *testlookup.Memo

	sourceMu sync.Mutex
	sources  map[string]string

	labelsOnce sync.Once
	labels     map[string]bool
	labelsWhy  string
}

// NewRun is an empty Run.
func NewRun() *Run { return &Run{lookup: testlookup.NewMemo()} }

// Lookup is the testlookup Memo of the run (nil without a Run).
func (w World) Lookup() *testlookup.Memo {
	if w.Run == nil {
		return nil
	}
	return w.Run.lookup
}
