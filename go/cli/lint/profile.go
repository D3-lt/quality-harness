package lint

import (
	"fmt"
	"os"
	"runtime/pprof"
	"runtime/trace"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"adrlint/corpus"
)

// The diagnosis hook of docs/port/perf.md: ADR_LINT_CPUPROFILE and ADR_LINT_TRACE name the output files,
// ADR_LINT_STATS prints the subprocess counts on stderr. All unset, it costs nothing.
var recMu sync.Mutex
var recTimes []string

// recordDone notes one record's wall time and start offset (ADR_LINT_STATS only).
func recordDone(p string, t0 time.Time) {
	if os.Getenv("ADR_LINT_STATS") == "" {
		return
	}
	recMu.Lock()
	recTimes = append(recTimes, fmt.Sprintf("rec %6dms start=%5dms %s", time.Since(t0).Milliseconds(), t0.Sub(runStart).Milliseconds(), p))
	recMu.Unlock()
}

var runStart = time.Now()

var gitCalls, bashCalls atomic.Int64

func profiling() (stop func()) {
	var stops []func()
	if f := os.Getenv("ADR_LINT_CPUPROFILE"); f != "" {
		if w, err := os.Create(f); err == nil {
			_ = pprof.StartCPUProfile(w)
			stops = append(stops, func() { pprof.StopCPUProfile(); w.Close() })
		}
	}
	if f := os.Getenv("ADR_LINT_TRACE"); f != "" {
		if w, err := os.Create(f); err == nil {
			_ = trace.Start(w)
			stops = append(stops, func() { trace.Stop(); w.Close() })
		}
	}
	if os.Getenv("ADR_LINT_STATS") != "" {
		if os.Getenv("ADR_LINT_STATS") != "" {
			stops = append(stops, func() {
				for _, l := range recTimes {
					fmt.Fprintln(os.Stderr, l)
				}
			})
		}
		stops = append(stops, func() { fmt.Fprintf(os.Stderr, "stats: git=%d bash=%d\n", gitCalls.Load(), bashCalls.Load()) })
	}
	return func() {
		for _, s := range stops {
			s()
		}
	}
}

type gitEntry struct {
	once sync.Once
	out  corpus.GitOut
	err  error
}

// Git is memoised like the file reads: during one run the repository does not change, and the same question
// (rev-parse of a directory, check-ignore of a list, show HEAD:path) came once per record (perf.md change 5).
func (c *cachedEnv) Git(in corpus.GitIn) (corpus.GitOut, error) {
	key := in.Dir + "\x00" + strings.Join(in.Args, "\x00") + "\x01" + in.Stdin
	c.mu.Lock()
	e := c.gits[key]
	if e == nil {
		e = &gitEntry{}
		c.gits[key] = e
	}
	c.mu.Unlock()
	e.once.Do(func() {
		gitCalls.Add(1)
		e.out, e.err = c.Env.Git(in)
	})
	return e.out, e.err
}
