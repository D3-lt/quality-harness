package next

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
)

// References identify a task in the corpus. Never turn a caller's ID into a path.
var taskRef = regexp.MustCompile(`^ADR-([0-9]{3}|[1-9][0-9]{3})/(T[0-9]+)$`)

// ValidTaskRef reports whether s is a reference in the form emitted by --brief.
func ValidTaskRef(s string) bool { return taskRef.MatchString(s) }

type InspectIn struct {
	Env      corpus.Env
	Dir, Ref string
}

type InspectOut struct {
	State, Action, Reason string
	Path, Root, Text      string
	RedStep               string
	Problem               string
}

type inspection struct {
	id string
	InspectOut
}

// InspectTask selects the same record as --task. Only expose the source
// that produced a reviewable answer, without reopening it after the check.
func InspectTask(in InspectIn) InspectOut {
	if !ValidTaskRef(in.Ref) || in.Dir == "" || strings.HasPrefix(in.Dir, "-") {
		return InspectOut{Problem: "expected a corpus and a reference such as ADR-001/T1"}
	}
	_, id, _ := strings.Cut(in.Ref, "/")
	r := newRun(in.Env, "")
	r.inspect = &inspection{id: id}
	result := r.answer([]string{in.Dir, "--task", in.Ref}, false)
	if result.Code == 1 {
		return InspectOut{Problem: strings.TrimSpace(result.Stderr)}
	}
	out := r.inspect.InspectOut
	if out.Action != "review_command" {
		out.Text = ""
	}
	return out
}

func compactRequest(args []string) bool {
	return contains(args, "--brief") || contains(args, "--task")
}

func compactArgs(args []string) (path, ref string, ok bool) {
	var chosen, asJSON bool
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--brief" && !chosen:
			chosen = true
		case a == "--task" && !chosen && i+1 < len(args) && ValidTaskRef(args[i+1]):
			i++
			ref, chosen = args[i], true
		case a == "--json" && !asJSON:
			asJSON = true
		case path == "" && a != "" && !strings.HasPrefix(a, "-"):
			path = a
		default:
			return "", "", false
		}
	}
	return path, ref, path != "" && chosen
}

// Ready describes dependencies. Even a ready task may be a plan or lack proof.
func readyAction(own owner, t Info) string {
	switch {
	case !own.hasStatus || own.status != "Accepted" || t.Unproven != nil || t.Foreign:
		return "inspect_evidence"
	case t.HumanObserved:
		return "needs_person"
	case strings.TrimSpace(deref(t.Acceptance)) == "":
		return "inspect_evidence"
	default:
		return "review_command"
	}
}

type brief struct {
	Done      int      `json:"done"`
	Blocked   int      `json:"blocked"`
	Stopped   int      `json:"stopped"`
	Inspect   []string `json:"inspect_evidence"`
	Human     []string `json:"needs_person"`
	Review    []string `json:"review_command"`
	Decisions []string `json:"awaiting_decision,omitempty"`
}

func (r *run) briefRef(n int, id string) string {
	key := fmt.Sprintf("ADR-%03d/%s", n, id)
	if !ValidTaskRef(key) {
		r.eprint(fmt.Sprintf("adr-next: cannot address %q by short reference", key))
		return ""
	}
	return key
}

// Build the projection directly from the same buckets as the full report. Never
// publish partial totals: the compact answer has no list of unreadable inputs.
func (r *run) compact(root, ref string) int {
	var pick *int
	var id string
	if ref != "" {
		number, task, _ := strings.Cut(ref, "/")
		n, _ := recordNumber(number, true)
		pick, id = &n, task
	}
	records, unreadable := r.corpusRecords(root, pick)
	if len(unreadable) != 0 {
		for _, bad := range unreadable {
			r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", bad.name, bad.why))
		}
		return 1
	}
	if len(records) == 0 {
		if ref == "" {
			r.eprint("adr-next: no records with tasks found in corpus " + r.homeShown(root))
		} else {
			r.eprint("adr-next: no such task " + ref + " in " + r.homeShown(root))
		}
		return 1
	}
	summary := brief{Inspect: []string{}, Human: []string{}, Review: []string{}}
	seen := make(map[int]bool)
	for _, rec := range records {
		name := pyName(rec.dir)
		n, numbered := recordNumber(name, false)
		if !numbered || seen[n] || (pick != nil && len(records) != 1) {
			r.eprint(fmt.Sprintf("adr-next: %q needs a unique record number for a short reference; use --json for the full report", name))
			return 1
		}
		seen[n] = true
		b := r.classify(rec.set, r.corpusDir(rec.tasksDir))
		own := r.owningRecord(rec.tasksDir, rec.dir, ownerCheck{ci: true})
		if r.unreadableInputs(own, b) {
			return 1
		}
		if pick != nil {
			return r.detail(ref, id, own, b)
		}
		summary.Done += len(b.done)
		summary.Blocked += len(b.blocked)
		summary.Stopped += len(b.stopped)
		for _, t := range b.stopped {
			if t.decision == nil {
				continue
			}
			key := r.briefRef(n, t.ID)
			if key == "" {
				return 1
			}
			summary.Decisions = append(summary.Decisions, key)
		}
		for _, t := range b.ready {
			key := r.briefRef(n, t.ID)
			if key == "" {
				return 1
			}
			switch readyAction(own, t) {
			case "needs_person":
				summary.Human = append(summary.Human, key)
			case "review_command":
				summary.Review = append(summary.Review, key)
			default:
				summary.Inspect = append(summary.Inspect, key)
			}
		}
	}
	slices.Sort(summary.Inspect)
	slices.Sort(summary.Human)
	slices.Sort(summary.Review)
	slices.Sort(summary.Decisions)
	data, _ := json.Marshal(summary)
	r.print(string(data))
	if len(summary.Inspect)+len(summary.Human)+len(summary.Review) == 0 {
		return 3
	}
	return 0
}

func (r *run) detail(ref, id string, own owner, b buckets) int {
	for _, group := range []struct {
		state string
		tasks []Info
	}{{"ready", b.ready}, {"done", b.done}, {"blocked", b.blocked}, {"stopped", b.stopped}} {
		for _, t := range group.tasks {
			if t.ID != id {
				continue
			}
			if len(t.Duplicate) > 0 {
				r.eprint("adr-next: ambiguous task " + ref)
				return 1
			}
			ownerProblem := ""
			if !own.hasStatus {
				ownerProblem = own.why
				if !own.found {
					ownerProblem = "no owning record found"
				}
			}
			if dst := r.inspect; dst != nil {
				dst.State = group.state
				dst.Reason = deref(t.StoppedBy)
				if len(t.BlockedBy) > 0 {
					dst.Reason = "Waiting for " + strings.Join(t.BlockedBy, ", ")
				}
				if group.state != "ready" {
					return 3
				}
				dst.Action, dst.Reason = readyAction(own, t), deref(t.Unproven)
				if dst.Action == "inspect_evidence" && dst.Reason == "" {
					switch {
					case !own.hasStatus:
						dst.Reason = ownerProblem
					case own.status != "Accepted":
						dst.Reason = "Owner status is " + own.status
					case t.Foreign:
						dst.Reason = "Check the task owner"
					default:
						dst.Reason = "Missing runnable Acceptance"
					}
				}
				if dst.Action == "review_command" && t.redStep != "" {
					w := r.world(dst.Root)
					if checksio.LockBlocksDone(checksio.LockBlocksDoneIn{World: w, Lookup: checksio.GoTestLookup{World: w}, Text: dst.Text}).Blocks {
						dst.Action, dst.Reason = "inspect_evidence", "The test lock no longer verifies. Check adr-lint before continuing."
					} else {
						dst.RedStep = t.redStep
					}
				}
				return 0
			}
			out := object{{"ref", ref}, {"state", group.state}, {"status", statusValue(own)}, {"task", t.value()}}
			if !own.hasStatus {
				out = append(out, member{"owner_problem", ownerProblem})
			}
			code := 3
			if group.state == "ready" {
				out = append(out, member{"action", readyAction(own, t)})
				code = 0
			}
			r.print(dumps(out, false))
			return code
		}
	}
	r.eprint("adr-next: no such task " + ref)
	return 1
}
