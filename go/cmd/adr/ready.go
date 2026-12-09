package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"adrlint/corpus"
	"adrlint/inputs"
	"adrlint/next"
)

// Readiness is adr-next's, never a second copy of its rules: `adr state next` asks package next, the code the adr-next
// binary runs, for `adr-next <dir> --json` in this process and reads its answer. The runner is a port, so a test can
// hand it a fake.

type readyIn struct{ Dir string } // a record's tasks directory, or the corpus directory

type readyTask struct {
	ID        string   `json:"id"`
	BlockedBy []string `json:"blocked_by"`
	node      string   // ADR-N/Tn, filled from the record
}

type readyRecord struct {
	ID        string // ADR-007
	Ready     []readyTask
	Blocked   []readyTask
	Stopped   []readyTask
	Status    *string
	Undecided *bool
}

// readyOut is adr-next's records and every question the answer asked of the outside (package inputs' recorder), so
// state next can ask them again under its lock and know the answer still stands.
type readyOut struct {
	Records []readyRecord
	Inputs  []inputs.Recorded
}

// readiness answers adr-next's records for a directory.
type readiness func(readyIn) (readyOut, error)

type nextRecordJSON struct {
	TasksDir  *string     `json:"tasks_dir"`
	Ready     []readyTask `json:"ready"`
	Blocked   []readyTask `json:"blocked"`
	Stopped   []readyTask `json:"stopped"`
	Status    *string     `json:"status"`
	Undecided *bool       `json:"undecided"`
}

var recordDir = regexp.MustCompile(`^(ADR-\d+)`)

// decodeReady reads both of adr-next's JSON shapes: one record ({tasks_dir, ready, ...}) and a corpus ({records}).
func decodeReady(stdout []byte) (readyOut, error) {
	var corpusShape struct {
		Records map[string]nextRecordJSON `json:"records"`
	}
	var one nextRecordJSON
	if err := json.Unmarshal(stdout, &corpusShape); err != nil {
		return readyOut{}, err
	}
	recs := corpusShape.Records
	if recs == nil {
		if err := json.Unmarshal(stdout, &one); err != nil {
			return readyOut{}, err
		}
		recs = map[string]nextRecordJSON{"": one}
	}
	names := make([]string, 0, len(recs))
	for k := range recs {
		names = append(names, k)
	}
	sort.Strings(names)
	var out readyOut
	for _, k := range names {
		r := recs[k]
		if r.TasksDir == nil {
			continue
		}
		m := recordDir.FindStringSubmatch(filepath.Base(filepath.Dir(filepath.FromSlash(*r.TasksDir))))
		if m == nil {
			continue
		}
		rr := readyRecord{ID: m[1], Status: r.Status, Undecided: r.Undecided}
		for _, list := range []struct {
			in  []readyTask
			out *[]readyTask
		}{{r.Ready, &rr.Ready}, {r.Blocked, &rr.Blocked}, {r.Stopped, &rr.Stopped}} {
			for _, t := range list.in {
				t.node = m[1] + "/" + t.ID
				*list.out = append(*list.out, t)
			}
		}
		out.Records = append(out.Records, rr)
	}
	return out, nil
}

// readyTasks are the ready tasks of Accepted records, in adr-next's order.
func readyTasks(recs []readyRecord) []readyTask {
	var out []readyTask
	for _, r := range recs {
		if r.Undecided != nil && !*r.Undecided {
			out = append(out, r.Ready...)
		}
	}
	return out
}

// nextReady answers readiness with package next over env: no process, no python3, nothing to find on disk. The query
// runs over a recorder of env, and its inputs come back with the answer.
func nextReady(env corpus.Env) readiness {
	return func(in readyIn) (readyOut, error) {
		rec := inputs.NewRec(env)
		res := next.Main(next.MainIn{Env: rec, Adopter: rec, Args: []string{in.Dir, "--json"}})
		if res.Code != 0 && res.Code != 3 {
			return readyOut{}, fmt.Errorf("adr-next could not answer for %s: exit %d: %s", in.Dir, res.Code, strings.TrimSpace(res.Stderr))
		}
		out, err := decodeReady([]byte(res.Stdout))
		if err != nil {
			return readyOut{}, fmt.Errorf("adr-next answered something other than its JSON: %v", err)
		}
		if why := rec.Impure(); why != "" {
			return readyOut{}, errStale{"adr-next's answer cannot be checked again: " + why}
		}
		out.Inputs = rec.Inputs()
		return out, nil
	}
}
