// Package dynamic finds tests whose result or time drifts between runs of the same commit (one `go test -json`
// file per host run). Pure over the parsed events: no clock, no sleep.
package dynamic

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
)

const (
	defaultBound = 3.0
	minMax       = 0.5 // seconds: a test whose slowest run is below this never drifts by time
)

// In is the input of Run.
type In struct {
	Files []string                     // go test -json output, one per run
	Bound float64                      // max/min elapsed ratio; 0 = 3.0
	Read  func(string) ([]byte, error) // nil = os.ReadFile
}

// Out is the result of Run.
type Out struct {
	Lines    []string // one line per finding, sorted by package then test
	Drifting int      // tests with at least one finding
}

type result struct {
	pass    bool
	elapsed float64
}

type event struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
}

// Run compares the runs in in.Files.
func Run(in In) (Out, error) {
	read := in.Read
	if read == nil {
		read = os.ReadFile
	}
	bound := in.Bound
	if bound <= 0 {
		bound = defaultBound
	}
	runs := make([]map[string]result, len(in.Files))
	for i, f := range in.Files {
		data, err := read(f)
		if err != nil {
			return Out{}, err
		}
		m, err := parse(data)
		if err != nil {
			return Out{}, fmt.Errorf("%s: %w", f, err)
		}
		runs[i] = m
	}
	return compare(in.Files, runs, bound), nil
}

func parse(data []byte) (map[string]result, error) {
	m := map[string]result{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue // build chatter between events
		}
		var e event
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, err
		}
		if e.Test == "" || (e.Action != "pass" && e.Action != "fail") {
			continue
		}
		m[e.Package+"\x00"+e.Test] = result{pass: e.Action == "pass", elapsed: e.Elapsed}
	}
	return m, sc.Err()
}

func compare(files []string, runs []map[string]result, bound float64) Out {
	keys := map[string]bool{}
	for _, r := range runs {
		for k := range r {
			keys[k] = true
		}
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	var out Out
	for _, k := range sorted {
		pkg, name, _ := strings.Cut(k, "\x00")
		label := pkg + " " + name
		var failed, absent []string
		lo, hi, seen := math.Inf(1), 0.0, 0
		for i, r := range runs {
			res, ok := r[k]
			if !ok {
				absent = append(absent, files[i])
				continue
			}
			seen++
			if !res.pass {
				failed = append(failed, files[i])
			}
			lo, hi = math.Min(lo, res.elapsed), math.Max(hi, res.elapsed)
		}
		n := len(runs)
		before := len(out.Lines)
		if len(absent) > 0 {
			out.Lines = append(out.Lines, fmt.Sprintf("%s: absent from %d of %d runs (%s)", label, len(absent), n, strings.Join(absent, ", ")))
		}
		if len(failed) > 0 && len(failed) < seen {
			out.Lines = append(out.Lines, fmt.Sprintf("%s: fails on %d of %d runs (%s)", label, len(failed), n, strings.Join(failed, ", ")))
		}
		if seen > 1 && hi >= minMax {
			ratio := math.Inf(1)
			if lo > 0 {
				ratio = hi / lo
			}
			if ratio > bound {
				out.Lines = append(out.Lines, fmt.Sprintf("%s: %.2f s .. %.2f s across %d runs (x%.1f)", label, lo, hi, seen, ratio))
			}
		}
		if len(out.Lines) > before {
			out.Drifting++
		}
	}
	return out
}
