package rows

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"adrlint/corpus"
)

// The fixture is Python's own answer (testdata/gen.py): every case holds an input and what record.py / adr-lint
// returned for it. Go must return the same, compared as JSON values.

type fixture struct {
	Today [3]int `json:"today"`
	Cells []struct {
		In  string   `json:"in"`
		Out []string `json:"out"`
	} `json:"cells"`
	Scan []struct {
		Lines     []string `json:"lines"`
		Change    []any    `json:"scan_change"`
		ChangeRd  []any    `json:"scan_change_readme"`
		Status    []any    `json:"scan_status"`
		StatusRd  []any    `json:"scan_status_readme"`
		TableRows []any    `json:"table_rows"`
		Rows      []any    `json:"rows"`
		Data      []any    `json:"data"`
	} `json:"scan"`
	Rows []struct {
		Line  string                       `json:"line"`
		Match map[string]map[string]string `json:"match"`
		Sha   *string                      `json:"sha"`
		Fits  map[string]bool              `json:"fits"`
		Date  *string                      `json:"date"`
	} `json:"rows"`
	Fits []struct {
		Sha  *string         `json:"sha"`
		Fits map[string]bool `json:"fits"`
	} `json:"fits"`
	Status []struct {
		Text    string     `json:"text"`
		Status  [2]*string `json:"status"`
		Labels  []string   `json:"labels"`
		Section *string    `json:"section"`
	} `json:"status"`
	Words []struct {
		In   *string `json:"in"`
		Word *string `json:"word"`
		Kind *string `json:"kind"`
	} `json:"words"`
}

type misses struct {
	t     *testing.T
	group string
	n     int
}

func (m *misses) check(input any, got, want any) {
	if reflect.DeepEqual(norm(got), norm(want)) {
		return
	}
	m.n++
	if m.n <= 4 {
		m.t.Errorf("%s: input %q\n got  %s\n want %s", m.group, fmt.Sprint(input), js(got), js(want))
	}
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func norm(v any) any {
	var out any
	_ = json.Unmarshal([]byte(js(v)), &out)
	return out
}

func scanShape(rows []ScanRow, lines []string, m *misses) []any {
	out := []any{}
	for _, r := range rows {
		if lines[r.Index] != r.Line {
			m.check(r.Index, r.Line, lines[r.Index])
		}
		out = append(out, []any{r.Index, r.Found, r.Header})
	}
	return out
}

func strp(s string, ok bool) any {
	if !ok {
		return nil
	}
	return s
}

func TestFixture(t *testing.T) {
	f, err := os.Open("testdata/cases.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.NewDecoder(zr).Decode(&fx); err != nil {
		t.Fatal(err)
	}
	today := Date{fx.Today[0], fx.Today[1], fx.Today[2]}

	m := &misses{t: t, group: "cells"}
	for _, c := range fx.Cells {
		m.check(c.In, GFMTableCells(CellsIn{Line: c.In}).Cells, c.Out)
	}
	m.group = "scan"
	for _, c := range fx.Scan {
		m.check(c.Lines, scanShape(GFMTableScan(ScanIn{Lines: c.Lines}).Rows, c.Lines, m), c.Change)
		m.check(c.Lines, scanShape(GFMTableScan(ScanIn{Lines: c.Lines, Readme: true}).Rows, c.Lines, m), c.ChangeRd)
		m.check(c.Lines, scanShape(GFMTableScan(ScanIn{Lines: c.Lines, Column: "status"}).Rows, c.Lines, m), c.Status)
		m.check(c.Lines, scanShape(GFMTableScan(ScanIn{Lines: c.Lines, Column: "status", Readme: true}).Rows, c.Lines, m), c.StatusRd)
		tr := []any{}
		for _, r := range GFMTableRows(ScanIn{Lines: c.Lines}).Rows {
			tr = append(tr, []any{r.Line, r.Found})
		}
		m.check(c.Lines, tr, c.TableRows)
		rows := []any{}
		for _, r := range GFMRows(RowsIn{Lines: c.Lines}).Rows {
			if c.Lines[r.Index] != r.Line {
				m.check(r.Index, r.Line, c.Lines[r.Index])
			}
			rows = append(rows, []any{r.Index, r.Cells, r.Found, r.Header, r.Delimiter})
		}
		m.check(c.Lines, rows, c.Rows)
		data := []any{}
		for _, r := range GFMDataRows(RowsIn{Lines: c.Lines}).Rows {
			data = append(data, r.Index)
		}
		m.check(c.Lines, data, c.Data)
	}
	kinds := map[string]RowKind{"mlog_human": MlogHuman, "mlog": Mlog, "mlog_digest": MlogDigest, "vlog": Vlog,
		"vlog_digest": VlogDigest, "vlog_timed": VlogTimed, "vlog_legacy": VlogLegacy}
	m.group = "rows"
	for _, c := range fx.Rows {
		for name, kind := range kinds {
			got := MatchRow(MatchIn{Kind: kind, Line: c.Line})
			var gotV any
			if got.Matched {
				gotV = got.Groups
			}
			var wantV any
			if want := c.Match[name]; want != nil {
				wantV = want
			}
			m.check(name+" "+c.Line, gotV, wantV)
		}
		sha := RowSha(RowShaIn{Row: c.Line})
		m.check(c.Line, strp(sha.Sha, sha.Found), strp2(c.Sha))
		for format, want := range c.Fits {
			f := map[string]string{"sha1": "sha1", "sha256": "sha256", "None": ""}[format]
			m.check(c.Line+" "+format, ShaFits(ShaFitsIn{Sha: sha.Sha, HasSha: sha.Found, Format: f}).Fits, want)
		}
		d := RowDateProblem(DateProblemIn{Line: c.Line, Today: today})
		m.check(c.Line, strp(d.Problem, d.Found), strp2(c.Date))
	}
	m.group = "fits"
	for _, c := range fx.Fits {
		for format, want := range c.Fits {
			f := map[string]string{"sha1": "sha1", "sha256": "sha256", "None": ""}[format]
			in := ShaFitsIn{Format: f, HasSha: c.Sha != nil}
			if c.Sha != nil {
				in.Sha = *c.Sha
			}
			m.check(fmt.Sprint(c.Sha, format), ShaFits(in).Fits, want)
		}
	}
	m.group = "status"
	for _, c := range fx.Status {
		s := RecordStatus(StatusIn{Text: c.Text})
		var want any = []any{nil, nil}
		if c.Status[0] != nil {
			want = []any{*c.Status[0], *c.Status[1]}
		}
		var got any = []any{nil, nil}
		if s.Found {
			got = []any{s.Value, s.Source}
		}
		head := c.Text
		if len(head) > 200 {
			head = head[:200]
		}
		m.check(head, got, want)
		labels := StatusLabels(StatusIn{Text: c.Text}).Labels
		if labels == nil {
			labels = []string{}
		}
		m.check(head, labels, c.Labels)
		sec := StatusSection(StatusIn{Text: c.Text})
		m.check(head, strp(sec.Value, sec.Found), strp2(c.Section))
	}
	m.group = "words"
	for _, c := range fx.Words {
		in := WordIn{}
		if c.In != nil {
			in.Value = *c.In
		}
		w := StatusWord(in)
		m.check(in.Value, strp(w.Word, w.Found), strp2(c.Word))
		k := StatusKind(in)
		m.check(in.Value, strp(k.Kind, k.Found), strp2(c.Kind))
	}
}

func strp2(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestClockDefault(t *testing.T) {
	line := "- 2026-12-10 · deadbeef · exit 0 · `x`"
	day := func(d int) *corpus.Fake {
		return corpus.NewFake(corpus.NewFakeIn{Now: time.Date(2026, 12, d, 12, 0, 0, 0, time.Local)})
	}
	got := RowDateProblem(DateProblemIn{Line: line, Env: day(8)})
	if !got.Found || got.Problem != "is dated 2026-12-10, after today" {
		t.Fatalf("got %+v", got)
	}
	if RowDateProblem(DateProblemIn{Line: line, Env: day(9)}).Found {
		t.Fatal("a day ahead must pass")
	}
}
