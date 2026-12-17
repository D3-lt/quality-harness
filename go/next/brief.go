package next

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// References identify a task in the corpus. Never turn a caller's ID into a path.
var taskRef = regexp.MustCompile(`^ADR-([0-9]{3}|[1-9][0-9]{3})/(T[0-9]+)$`)

// ValidTaskRef reports whether s is a reference in the form emitted by --brief.
func ValidTaskRef(s string) bool { return taskRef.MatchString(s) }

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
			out := object{{"ref", ref}, {"state", group.state}, {"status", statusValue(own)}, {"task", t.value()}}
			if !own.hasStatus {
				reason := own.why
				if !own.found {
					reason = "no owning record found"
				}
				out = append(out, member{"owner_problem", reason})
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
