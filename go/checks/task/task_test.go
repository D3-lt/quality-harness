package task

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"adrlint/bundle"
	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/report"
)

type fixtureInfo struct {
	Dep, Produces, Consumes string
	VLog                    []string `json:"vlog"`
	MLog                    []string `json:"mlog"`
	HasMLog                 bool     `json:"has_mlog"`
	Human                   bool     `json:"human"`
	AccAll                  string   `json:"acc_all"`
	AccFirst                *string  `json:"acc_first"`
	Tests                   [][2]string
	Adds                    []string
	RestsOn                 any `json:"rests_on"`
}

type fixtureCase struct {
	Label    string
	Name     string
	Stems    []string
	Ref      *string
	Text     *string
	Blocking []string
	Advice   []string
	Unproven []string
	Covers   []string
	Info     *fixtureInfo
}

type fixtures struct {
	Cases []fixtureCase
	Shell map[string][2]string
}

// replayShell answers `bash -n` with what Python's own run recorded for the same fence.
type replayShell struct{ answers map[string][2]string }

func (r replayShell) Syntax(in SyntaxIn) SyntaxOut {
	sum := sha256.Sum256([]byte(in.Fence))
	a, ok := r.answers[hex.EncodeToString(sum[:])]
	if !ok {
		return SyntaxOut{Status: "unrun", Detail: "no recorded answer for this fence"}
	}
	return SyntaxOut{Status: a[0], Detail: a[1]}
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestCheckTaskMatchesPython(t *testing.T) {
	f, err := os.Open("testdata/fixtures.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var fx fixtures
	if err := json.NewDecoder(zr).Decode(&fx); err != nil {
		t.Fatal(err)
	}
	bf, err := os.Open("../testdata/corpus.tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer bf.Close()
	b, err := bundle.Read(bundle.ReadIn{R: bf})
	if err != nil {
		t.Fatal(err)
	}
	shell := replayShell{fx.Shell}
	bad := 0
	for _, c := range fx.Cases {
		text := ""
		switch {
		case c.Text != nil:
			text = *c.Text
		case c.Ref != nil:
			text = corpus.DecodeReplace([]byte(b.Files[*c.Ref]))
		}
		errs := &report.Findings{}
		out := CheckTask(CheckIn{World: checksio.World{Env: corpus.Real{}}, Shell: shell, Name: c.Name, Text: text, AllStems: c.Stems, Errors: errs})
		label := c.Label + " " + c.Name
		fail := func(what string, got, want any) {
			bad++
			if bad <= 8 {
				t.Errorf("%s: %s\n got  %v\n want %v", label, what, got, want)
			}
		}
		if !reflect.DeepEqual(nz(errs.Blocking), nz(c.Blocking)) {
			fail("blocking", errs.Blocking, c.Blocking)
		}
		if !reflect.DeepEqual(nz(errs.Advice), nz(c.Advice)) {
			fail("advice", errs.Advice, c.Advice)
		}
		if !reflect.DeepEqual(nz(errs.Unproven), nz(c.Unproven)) {
			fail("unproven", errs.Unproven, c.Unproven)
		}
		if (out.Info == nil) != (c.Info == nil) {
			fail("info presence", out.Info != nil, c.Info != nil)
			continue
		}
		if out.Info == nil {
			continue
		}
		if !reflect.DeepEqual(nz(sorted(out.Covers)), nz(sorted(c.Covers))) {
			fail("covers", out.Covers, c.Covers)
		}
		i, w := out.Info, c.Info
		var tests [][2]string
		for _, tr := range i.Tests {
			tests = append(tests, [2]string{tr.Name, tr.Rel})
		}
		first := (*string)(nil)
		if i.HasAccFirst {
			first = &i.AccFirst
		}
		if !reflect.DeepEqual(first, w.AccFirst) && !(first != nil && w.AccFirst != nil && *first == *w.AccFirst) {
			fail("acc_first", first, w.AccFirst)
		}
		var rests any
		switch i.RestsState {
		case RestsList:
			rests = nz(i.RestsOn)
		case RestsUnreadable:
			rests = "unreadable"
		}
		wantRests := w.RestsOn
		if l, ok := wantRests.([]any); ok {
			var ss []string
			for _, x := range l {
				ss = append(ss, x.(string))
			}
			wantRests = nz(ss)
		}
		got := fixtureInfo{Dep: i.Dep, Produces: i.Produces, Consumes: i.Consumes, VLog: nz(i.VLog), MLog: nz(i.MLog), HasMLog: i.HasMLog,
			Human: i.Human, AccAll: i.AccAll, Tests: tests, Adds: nz(i.Adds), RestsOn: rests}
		want := fixtureInfo{Dep: w.Dep, Produces: w.Produces, Consumes: w.Consumes, VLog: nz(w.VLog), MLog: nz(w.MLog), HasMLog: w.HasMLog,
			Human: w.Human, AccAll: w.AccAll, Tests: w.Tests, Adds: nz(w.Adds), RestsOn: wantRests}
		if got.Tests == nil {
			got.Tests = [][2]string{}
		}
		if want.Tests == nil {
			want.Tests = [][2]string{}
		}
		sortStrings := func(s []string) []string { c := append([]string(nil), s...); sort.Strings(c); return c }
		got.Adds, want.Adds = sortStrings(got.Adds), sortStrings(want.Adds)
		if !reflect.DeepEqual(got, want) {
			fail("info", got, want)
		}
	}
	if bad > 0 {
		t.Fatalf("%d of %d fixtures differ from Python", bad, len(fx.Cases))
	}
	_ = strings.TrimSpace
}

func TestShellFenceHelpers(t *testing.T) {
	if got := inertNegatedGuards("set -e\n! grep -q FAIL out\ntrue"); len(got) != 1 || got[0] != "! grep -q FAIL out" {
		t.Fatalf("inert guard not found: %q", got)
	}
	if got := inertNegatedGuards("set -o pipefail\n! grep -q FAIL out\ntrue"); len(got) != 0 {
		t.Fatalf("pipefail alone is not errexit: %q", got)
	}
	if uncollectedBackgroundJobs("a &\nwait") != "wait" || uncollectedBackgroundJobs("a & p=$!\nwait $p") != "" {
		t.Fatal("background wait")
	}
	if !namesACheck("`git log`") || namesACheck("when the weather clears") {
		t.Fatal("names a check")
	}
}
func sorted(s []string) []string { c := append([]string(nil), s...); sort.Strings(c); return c }
