//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Time a real, freshly started process. QH_BENCH_BIN can also name an
// installed bin/qh to include its checksum and platform selection.
func BenchmarkCorpus(b *testing.B) {
	bin := os.Getenv("QH_BENCH_BIN")
	if !filepath.IsAbs(bin) {
		b.Skip("set QH_BENCH_BIN to an absolute qh executable")
	}
	n := 300
	if raw := os.Getenv("QH_BENCH_RECORDS"); raw != "" {
		var err error
		n, err = strconv.Atoi(raw)
		if err != nil || n < 1 || n > 999 {
			b.Fatal("QH_BENCH_RECORDS must be 1..999")
		}
	}
	home := b.TempDir()
	root := filepath.Join(home, "fixture")
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "QUALITY_HARNESS_STATE_DIR", "CLAUDE_PLUGIN_DATA"} {
		b.Setenv(key, home)
	}
	for _, variable := range os.Environ() {
		if strings.HasPrefix(variable, "GIT_") && !strings.HasPrefix(variable, "GIT_TRACE2_EVENT=") {
			key, _, _ := strings.Cut(variable, "=")
			if err := os.Unsetenv(key); err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { _, value, _ := strings.Cut(variable, "="); os.Setenv(key, value) })
		}
	}
	b.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	b.Setenv("CLAUDE_ENV_FILE", "")
	b.Setenv("QH_PLUGIN_ROOT", "")
	b.Setenv("QUALITY_HARNESS_NO_MRW", "1")
	list := benchmarkFixture(b, root, n)
	before := os.Getenv("QH_BENCH_COMPARE")
	bench := func(name string, args ...string) {
		b.Run(name, func(b *testing.B) {
			// A prior sub-benchmark (or comparison executable) must not warm
			// this command's on-disk verdict index.
			index := filepath.Join(b.TempDir(), "adr.index")
			b.Setenv("QH_ADR_LINT_INDEX_FILE", index+".comparison")
			var samples []float64
			var peak, stdoutBytes int64
			var reference []byte
			run := func(program string) ([]byte, float64) {
				ctx, cancel := context.WithTimeout(b.Context(), 3*time.Minute)
				defer cancel()
				cmd := exec.CommandContext(ctx, program, args...)
				cmd.Dir = root
				var diagnostics bytes.Buffer
				cmd.Stderr = &diagnostics
				start := time.Now()
				out, err := cmd.Output()
				elapsed := time.Since(start).Seconds()
				if err != nil {
					b.Fatalf("%v: %v\n%s\n%s", args, err, diagnostics.Bytes(), out)
				}
				rss := cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss
				if runtime.GOOS == "linux" {
					rss *= 1024
				}
				peak = max(peak, rss)
				return out, elapsed
			}
			if before != "" {
				old, _ := run(before)
				reference = benchmarkResult(b, name, old, n)
				peak = 0
			}
			b.Setenv("QH_ADR_LINT_INDEX_FILE", index)
			for b.Loop() {
				out, elapsed := run(bin)
				b.StopTimer()
				samples = append(samples, elapsed)
				stdoutBytes += int64(len(out))
				got := benchmarkResult(b, name, out, n)
				if reference == nil {
					reference = got
				} else if !bytes.Equal(reference, got) {
					b.Fatalf("%s changed its answer", name)
				}
				b.StartTimer()
			}
			b.ReportMetric(samples[0], "first-sec")
			b.ReportMetric(float64(peak)/(1<<20), "peak-MiB")
			b.ReportMetric(float64(stdoutBytes)/float64(len(samples)), "stdout-B")
			if len(samples) > 1 {
				repeat := samples[1:]
				slices.Sort(repeat)
				b.ReportMetric((repeat[(len(repeat)-1)/2]+repeat[len(repeat)/2])/2, "repeat-sec")
			}
		})
	}
	for _, args := range [][]string{
		{"--version"}, {"orientation"}, {"adr-context", "--json", "src/p001.go"},
		{"adr-state", "--json"}, {"work-next", "--json"}, {"adr-next", "docs/adr", "--all", "--json"},
		{"adr-lint", "--batch", list}, {"corpus-probe", "--json"},
	} {
		bench(strings.TrimPrefix(args[0], "--"), args...)
	}
	// Older comparison binaries only support the full adr-next report.
	if before == "" {
		bench("adr-next-brief", "adr-next", "docs/adr", "--brief")
		bench("adr-next-task", "adr-next", "docs/adr", "--task", "ADR-001/T1")
	}
}

func TestCorpusBenchmarkKeepsVerdicts(t *testing.T) {
	compare := func(result string) []byte {
		return benchmarkResult(t, "corpus-probe", []byte(result), 1)
	}
	const report = `{"look":"ok","records":[{"verdict":"pass"}],"couldNotRun":[],"probe":"first","timings":{},"load":1,"slowest":[]}`
	want := compare(`{"look":"ok","records":[{"verdict":"pass"}],"couldNotRun":[]}`)
	if !bytes.Equal(compare(report), want) {
		t.Fatal("run metadata affected the comparison")
	}
	if bytes.Equal(compare(strings.Replace(report, "pass", "fail", 1)), want) {
		t.Fatal("a different verdict disappeared from the comparison")
	}
}

func checkNextBenchmark(name string, out []byte, n int) error {
	var fields map[string]any
	if err := json.Unmarshal(out, &fields); err != nil {
		return err
	}
	if name == "adr-next-task" {
		task, _ := fields["task"].(map[string]any)
		if fields["ref"] != "ADR-001/T1" || fields["state"] != "ready" || fields["status"] != "Accepted" ||
			fields["action"] != "review_command" || task["id"] != "T1" {
			return fmt.Errorf("unexpected task answer: %s", out)
		}
		return nil
	}
	for _, key := range []string{"inspect_evidence", "needs_person"} {
		if group, ok := fields[key].([]any); !ok || len(group) != 0 {
			return fmt.Errorf("want an empty %s array, got %v", key, fields[key])
		}
	}
	if fields["done"] != float64(0) || fields["stopped"] != float64(0) || fields["blocked"] != float64(2*n) {
		return fmt.Errorf("got done=%v stopped=%v blocked=%v, want 0, 0, %d", fields["done"], fields["stopped"], fields["blocked"], 2*n)
	}
	ready, _ := fields["review_command"].([]any)
	if len(ready) != n {
		return fmt.Errorf("got %d review_command tasks, want %d", len(ready), n)
	}
	for i, ref := range ready {
		if want := fmt.Sprintf("ADR-%03d/T1", i+1); ref != want {
			return fmt.Errorf("review_command[%d] = %v, want %s", i, ref, want)
		}
	}
	return nil
}

func TestCorpusBenchmarkChecksNextModes(t *testing.T) {
	const brief = `{"review_command":["ADR-001/T1","ADR-002/T1"],"inspect_evidence":[],"needs_person":[],"done":0,"stopped":0,"blocked":4}`
	const task = `{"ref":"ADR-001/T1","state":"ready","status":"Accepted","action":"review_command","task":{"id":"T1"}}`
	benchmarkResult(t, "adr-next-brief", []byte(brief), 2)
	benchmarkResult(t, "adr-next-task", []byte(task), 2)
	for _, tc := range []struct{ name, body, from, to string }{
		{"adr-next-brief", brief, "ADR-002/T1", "ADR-001/T1"},
		{"adr-next-brief", brief, `"blocked":4`, `"blocked":3`},
		{"adr-next-brief", brief, "[]", "null"},
		{"adr-next-brief", brief, `"needs_person":[]`, `"needs_person":["ADR-001/T1"]`},
		{"adr-next-brief", brief, `"done":0,`, ""},
		{"adr-next-task", task, "ready", "blocked"},
		{"adr-next-task", task, "review_command", "inspect_evidence"},
		{"adr-next-task", task, `"id":"T1"`, `"id":"T2"`},
	} {
		bad := strings.Replace(tc.body, tc.from, tc.to, 1)
		if err := checkNextBenchmark(tc.name, []byte(bad), 2); err == nil {
			t.Errorf("%s accepted %s", tc.name, bad)
		}
	}
}

// Refuse a fast but incomplete read. Probe provenance and timings naturally
// vary across builds and calls, so compare only the observations.
func benchmarkResult(b testing.TB, name string, out []byte, n int) []byte {
	b.Helper()
	switch name {
	case "adr-next-brief", "adr-next-task":
		if err := checkNextBenchmark(name, out, n); err != nil {
			b.Fatal(err)
		}
	case "adr-next":
		var v struct {
			Records    map[string]struct{ Ready, Blocked []json.RawMessage }
			Unreadable []json.RawMessage
		}
		if err := json.Unmarshal(out, &v); err != nil {
			b.Fatal(err)
		}
		if len(v.Records) != n || len(v.Unreadable) != 0 {
			b.Fatalf("saw %d records, %d unreadable, want %d records", len(v.Records), len(v.Unreadable), n)
		}
		for key, record := range v.Records {
			if len(record.Ready) != 1 || len(record.Blocked) != 2 {
				b.Fatalf("%s: got %d ready and %d blocked", key, len(record.Ready), len(record.Blocked))
			}
		}
	case "work-next", "adr-state", "adr-context", "corpus-probe":
		var fields map[string]any
		if err := json.Unmarshal(out, &fields); err != nil {
			b.Fatal(err)
		}
		read := fields["read"]
		if name == "work-next" {
			read = fields["records"]
			if fields["tasks"] != float64(n*3) {
				b.Fatalf("saw %v tasks, want %d", fields["tasks"], n*3)
			}
		}
		if name == "corpus-probe" {
			read = float64(len(fields["records"].([]any)))
			if bad := fields["couldNotRun"].([]any); len(bad) > 0 {
				b.Fatal(bad)
			}
			for _, k := range []string{"probe", "timings", "load", "slowest"} {
				delete(fields, k)
			}
			out, _ = json.Marshal(fields)
		}
		if fields["look"] != "ok" || read != float64(n) {
			b.Fatalf("look=%v read=%v, want %d records", fields["look"], read, n)
		}
	case "adr-lint":
		if bytes.Count(out, []byte(" exit=0\n")) != n {
			b.Fatalf("missing lint answers, want %d", n)
		}
	}
	return out
}

func benchmarkFixture(b *testing.B, root string, n int) string {
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "fixtures", "ok", name))
		if err != nil {
			b.Fatal(err)
		}
		return string(data)
	}
	write := func(name, data string) {
		if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(data), 0600); err != nil {
			b.Fatal(err)
		}
	}
	record, task := read("ADR-001-selftest.md"), read("tasks/T1-fixture.md")
	index := read("tasks/README.md")
	head, row, ok := strings.Cut(index, "| 1 |")
	if !ok {
		b.Fatal("missing tasks fixture row")
	}
	write(filepath.Join(root, "docs", "adr", "spec-selftest.md"), read("spec-selftest.md"))
	var list strings.Builder
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("ADR-%03d", i)
		stem := filepath.Join("docs", "adr", id+"-selftest")
		src := fmt.Sprintf("src/p%03d.go", i)
		write(filepath.Join(root, src), "package fixture\n")
		write(filepath.Join(root, stem+".md"), strings.ReplaceAll(record, "ADR-001", id))
		fmt.Fprintln(&list, stem+".md")
		table := strings.ReplaceAll(head, "ADR-001", id)
		for j := 1; j <= 3; j++ {
			label := fmt.Sprintf("T%d-fixture", j)
			body := strings.NewReplacer("ADR-001", id, "T1-fixture", label, "fixtures/ok/tasks/T1-fixture.md", src).Replace(task)
			line := strings.ReplaceAll(row, "T1-fixture", label)
			if j > 1 {
				body = strings.Replace(body, "| add |", "| edit |", 1)
				dep := fmt.Sprintf("T%d", j-1)
				body = strings.Replace(body, "**Depends-on:** none", "**Depends-on:** "+dep, 1)
				line = strings.Replace(line, "| none |", "| "+dep+" |", 1)
			}
			write(filepath.Join(root, stem, "tasks", label+".md"), body)
			table += fmt.Sprintf("| %d |%s", j, line)
		}
		write(filepath.Join(root, stem, "tasks", "README.md"), table)
	}
	// The index uses HEAD's tree identity. An unborn branch would silently
	// disable it, measuring a full scan even on every repeat.
	for _, args := range [][]string{{"init", "-q"}, {"add", "--all"},
		{"-c", "user.name=Benchmark", "-c", "user.email=benchmark@example.invalid", "commit", "-qm", "Benchmark fixture"}} {
		cmd := exec.CommandContext(b.Context(), "git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("git: %v %s", err, out)
		}
	}
	path := filepath.Join(filepath.Dir(root), "records")
	write(path, list.String())
	return path
}
