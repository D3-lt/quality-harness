// Package checks holds the adr-lint checks that need only text.
//
// Words first (docs/port/00-index.md section 6 step 5; source plugin/bin/adr-lint):
//
//	a check is a pure function: In{texts, task facts} -> Out{findings}.
//	It reads no file, runs no git, prints nothing, and holds no clock.
//	The caller (the lint orchestrator, later) reads the files once, builds the In,
//	and hands Out to the one writer (package report), which orders and prints.
//
// Findings has two channels, as Python's Findings has: Blocking (errors.append)
// and Advice (errors.advise). The order inside a channel is the order the Python
// check appends; where Python iterates a set (check_readme) Go sorts.
//
// Ported here: CheckReadme, DagEdges, FindCycle, CheckDag, CheckContractTable,
// CheckLookalikeNames, CheckTaskStatusVocabulary, CheckPermanentDisposition,
// CheckDuplicateNumber, CheckFileCollisions, CheckRepeatedHeadings,
// CheckUnterminatedFence, CheckConflictMarkers.
//
// Every text, record and table rule is a one-line delegation (shared.go, gfm.go) to textx,
// grammar or grammar/rows.
package checks

// Findings is what a check returns: the two channels of Python's Findings.
type Findings struct {
	Blocking []string `json:"blocking"`
	Advice   []string `json:"advice"`
}

// Task is the part of a task file's info dict the text checks read, in the
// order Python's infos dict holds the tasks (task_order).
type Task struct {
	ID       string   `json:"id"`
	Dep      string   `json:"dep"`
	Produces string   `json:"produces"`
	Consumes string   `json:"consumes"`
	Adds     []string `json:"adds"`
	// Text is the task file's text; HasText is false when the file has no path
	// or could not be read (Python: declared = None).
	Text    string `json:"text"`
	HasText bool   `json:"has_text"`
}

// orderedTasks mirrors a dict: a repeated id keeps its first place, takes the last value.
func orderedTasks(tasks []Task) ([]string, map[string]Task) {
	var order []string
	m := map[string]Task{}
	for _, t := range tasks {
		if _, ok := m[t.ID]; !ok {
			order = append(order, t.ID)
		}
		m[t.ID] = t
	}
	return order, m
}
