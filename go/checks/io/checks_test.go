package checksio

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"adrlint/report"
)

type wantOut struct {
	Blocking []string `json:"blocking"`
	Advice   []string `json:"advice"`
	Unproven []string `json:"unproven"`
}

type lkEntry struct {
	Status string `json:"status"`
	View   string `json:"view"`
}

type snapEntry struct {
	HasCheck   bool       `json:"has_check"`
	Check      string     `json:"check"`
	Hasher     int        `json:"hasher"`
	Bodies     [][]string `json:"bodies"`
	Unproven   [][]string `json:"unproven"`
	Unreadable []string   `json:"unreadable"`
}

type legacyEntry struct {
	OK     bool   `json:"ok"`
	Digest string `json:"digest"`
}

type lookups struct {
	LK     map[string]lkEntry     `json:"lk"`
	Snap   map[string]snapEntry   `json:"snap"`
	Legacy map[string]legacyEntry `json:"legacy"`
}

type recEntry struct {
	OK       bool         `json:"ok"`
	Files    []RecordFile `json:"files"`
	Archived []int        `json:"archived"`
}

type caseTask struct {
	Task
	TextRef string `json:"text_ref"`
}

type run struct {
	Check string  `json:"check"`
	Out   wantOut `json:"out"`
	lookups
}

type fixture struct {
	Check string          `json:"check"`
	In    json.RawMessage `json:"in"`
	Out   json.RawMessage `json:"out"`
	Runs  []run           `json:"runs"`
	lookups
	Records recEntry `json:"records"`
}

type fixtureFile struct {
	Blobs map[string]string `json:"blobs"`
	Cases []fixture         `json:"cases"`
}

// replay answers the two ports with what Python answered when the fixtures were made.
type replay struct {
	l    lookups
	recs recEntry
	miss *[]string
}

func hash(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func (r replay) Lookup(in LookupIn) LookupOut {
	name := in.Name
	if in.Kind == "view" {
		name = ""
	}
	key := in.Kind + "|" + hash(in.Source) + "|" + name
	e, ok := r.l.LK[key]
	if !ok {
		*r.miss = append(*r.miss, "lookup "+in.Kind+" "+in.Path+" "+in.Name)
	}
	return LookupOut{Status: e.Status, View: e.View}
}

func (r replay) Snapshot(in SnapshotIn) SnapshotOut {
	var parts []string
	for _, t := range in.Tests {
		parts = append(parts, t.Name+"\x1f"+t.Rel)
	}
	h := "None"
	if in.Hasher != 0 {
		h = fmt.Sprint(in.Hasher)
	}
	key := strings.Join(parts, "\x1e") + "|" + h
	e, ok := r.l.Snap[key]
	if !ok {
		*r.miss = append(*r.miss, "snapshot "+key)
	}
	out := SnapshotOut{HasCheck: e.HasCheck, Check: e.Check, Hasher: e.Hasher, Bodies: map[[2]string]string{}, Unproven: map[[2]string]bool{}, Unreadable: map[string]bool{}}
	for _, b := range e.Bodies {
		out.Bodies[[2]string{b[0], b[1]}] = b[2]
	}
	for _, u := range e.Unproven {
		out.Unproven[[2]string{u[0], u[1]}] = true
	}
	for _, u := range e.Unreadable {
		out.Unreadable[u] = true
	}
	return out
}

func (r replay) LegacyDigest(in LegacyIn) LegacyOut {
	key := in.Rel + "|" + in.Name + "|" + in.Option
	e, ok := r.l.Legacy[key]
	if !ok {
		*r.miss = append(*r.miss, "legacy "+key)
	}
	return LegacyOut{Digest: e.Digest, OK: e.OK}
}

func (r replay) RecordFiles(RecordFilesIn) RecordFilesOut {
	return RecordFilesOut{Files: r.recs.Files, OK: r.recs.OK}
}

func (r replay) ArchivedNumbers(RecordFilesIn) ArchivedOut {
	return ArchivedOut{Numbers: r.recs.Archived}
}

func norm(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func diff(f *report.Findings, want wantOut) string {
	if reflect.DeepEqual(norm(f.Blocking), norm(want.Blocking)) && reflect.DeepEqual(norm(f.Advice), norm(want.Advice)) && reflect.DeepEqual(norm(f.Unproven), norm(want.Unproven)) {
		return ""
	}
	return fmt.Sprintf("\n got  B=%q A=%q U=%q\n want B=%q A=%q U=%q", f.Blocking, f.Advice, f.Unproven, want.Blocking, want.Advice, want.Unproven)
}

// TestPythonFixtures replays every case of testdata/fixtures.json.gz (gen.py: the Python checks over docs/adr, the
// negative corpora and hostile variants, real git) over the frozen world of testdata/world.json.gz (freeze_test.go).
func TestPythonFixtures(t *testing.T) { replayFixtures(t, frozenWorld(t)) }

func replayFixtures(t *testing.T, w World) {
	f, err := os.Open("testdata/fixtures.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtureFile
	if err := json.NewDecoder(zr).Decode(&fx); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	bad := 0
	fail := func(c fixture, name, d string) {
		bad++
		if bad <= 12 {
			t.Errorf("%s %s%s", c.Check, name, d)
		}
	}
	for _, c := range fx.Cases {
		var miss []string
		rp := replay{l: c.lookups, recs: c.Records, miss: &miss}
		switch c.Check {
		case "scenario":
			var in struct {
				Tasks     []caseTask `json:"tasks"`
				ReadmeRef string     `json:"readme_ref"`
				Record    string     `json:"record"`
				Variant   string     `json:"variant"`
			}
			if err := json.Unmarshal(c.In, &in); err != nil {
				t.Fatal(err)
			}
			var tasks []Task
			for _, ct := range in.Tasks {
				ct.Text = fx.Blobs[ct.TextRef]
				tasks = append(tasks, ct.Task)
			}
			readme := fx.Blobs[in.ReadmeRef]
			for _, r := range c.Runs {
				counts[r.Check]++
				rp := replay{l: r.lookups, miss: &miss}
				var f *report.Findings
				switch r.Check {
				case "receipts":
					f = CheckReceipts(ReceiptsIn{World: w, Tasks: tasks}).Findings
				case "verification":
					f = CheckVerification(VerificationIn{World: w, Tasks: tasks, Readme: readme}).Findings
				case "mutation":
					f = CheckMutationEvidence(MutationIn{Tasks: tasks, Readme: readme}).Findings
				case "testlock":
					f = CheckTestLock(TestLockIn{World: w, Lookup: rp, Tasks: tasks, Readme: readme, Record: in.Record}).Findings
				case "testsexist":
					f = CheckTestsExist(TestsExistIn{World: w, Lookup: rp, Tasks: tasks, Readme: readme, Record: in.Record}).Findings
				}
				if d := diff(f, r.Out); d != "" {
					fail(c, in.Record+" "+in.Variant+" "+r.Check, d)
				}
			}
		case "lane":
			counts["lane"]++
			var in struct {
				TextRef string `json:"text_ref"`
			}
			var want struct {
				Lane  string `json:"lane"`
				Needs bool   `json:"needs"`
			}
			json.Unmarshal(c.In, &in)
			json.Unmarshal(c.Out, &want)
			text := fx.Blobs[in.TextRef]
			got := TaskLane(TaskLaneIn{Text: text}).Lane
			needs := TaskNeedsMutant(TaskNeedsMutantIn{Text: text}).Needs
			if got != want.Lane || needs != want.Needs {
				fail(c, fmt.Sprintf("%q", text), fmt.Sprintf(" got %q/%v want %q/%v", got, needs, want.Lane, want.Needs))
			}
		case "pointers", "enforcement":
			counts[c.Check]++
			var in struct {
				Name      string `json:"name"`
				TextRef   string `json:"text_ref"`
				CorpusDir string `json:"corpus_dir"`
				GateDir   string `json:"gate_dir"`
			}
			json.Unmarshal(c.In, &in)
			var want wantOut
			json.Unmarshal(c.Out, &want)
			text := fx.Blobs[in.TextRef]
			var f *report.Findings
			if c.Check == "pointers" {
				f = CheckPointers(PointersIn{World: w, Records: rp, CorpusDir: in.CorpusDir, Name: in.Name, Text: text}).Findings
			} else {
				f = CheckEnforcement(EnforcementIn{World: w, Lookup: rp, Name: in.Name, Text: text, GateDir: in.GateDir}).Findings
			}
			if d := diff(f, want); d != "" {
				fail(c, in.Name, d)
			}
		case "cycles":
			counts["cycles"]++
			var in struct {
				CorpusDir string `json:"corpus_dir"`
			}
			var want wantOut
			json.Unmarshal(c.In, &in)
			json.Unmarshal(c.Out, &want)
			if d := diff(CheckCrossRecordCycles(CyclesIn{World: w, Records: rp, CorpusDir: in.CorpusDir}).Findings, want); d != "" {
				fail(c, in.CorpusDir, d)
			}
		case "citation":
			counts["citation"]++
			var in struct{ Receipt, Record, Entry string }
			var want wantOut
			json.Unmarshal(c.In, &in)
			json.Unmarshal(c.Out, &want)
			if d := diff(CheckPermanentFileCitation(FileCitationIn{World: w, Receipt: in.Receipt, Record: in.Record, Entry: in.Entry}).Findings, want); d != "" {
				fail(c, in.Receipt, d)
			}
		default:
			t.Fatalf("unknown check %q", c.Check)
		}
		if len(miss) > 0 {
			fail(c, "unreplayed port call", fmt.Sprint(miss))
		}
	}
	t.Logf("%d cases, %d records, counts %v, %d failing", len(fx.Cases), len(fx.Blobs), counts, bad)
	if bad > 0 {
		t.Fatalf("%d cases differ from Python", bad)
	}
}

// The wrapper rule: this package never touches the OS; everything outside comes in through corpus.Env.
func TestNoDirectOutsideCalls(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			switch imp.Path.Value {
			case `"os"`, `"os/exec"`, `"io/ioutil"`, `"net"`, `"net/http"`, `"time"`:
				t.Errorf("%s imports %s: outside things go through corpus.Env", name, imp.Path.Value)
			}
		}
	}
}
