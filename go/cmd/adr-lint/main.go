package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"adrlint/corpus"
	"adrlint/report"
)

func main() {
	env := corpus.Real{}
	args := os.Args[1:]
	profilingStop := profiling()
	if len(args) == 2 && args[0] == "--batch" {
		code := batch(env, args[1])
		profilingStop()
		os.Exit(code)
	}
	sh := newShared(env)
	ix := openIndexed(env, [][]string{args})
	var cmd command
	if v, ok := ix.hit(args); ok {
		cmd = v.command(0)
	} else if ix != nil {
		cmd = ix.lint(lintIn{Args: args})
	} else {
		cmd = sh.lint(lintIn{Args: args})
	}
	out, errText := split(cmd)
	fmt.Fprint(os.Stdout, out)
	fmt.Fprint(os.Stderr, errText)
	code := finish(sh, &cmd, nil)
	ix.save()
	os.Exit(code)
}

// split returns the record's stdout and stderr text. A single run keeps the two apart, as Python does.
func split(cmd command) (string, string) { return cmd.Out, cmd.Err }

func (sh *shared) updateSurvival(s *survive) (string, report.RecordSurvivalOut) {
	note := report.SurvivalPath(report.SurvivalPathIn{Env: sh.env, Start: s.Start})
	if !note.OK {
		return "", report.RecordSurvivalOut{}
	}
	// Workers share immutable inputs. The ordered writer must see the note its previous record just wrote.
	return note.Path, report.RecordSurvival(report.RecordSurvivalIn{Env: sh.env.Env, Path: note.Path, Key: s.Key, Messages: s.Advice})
}

// finish is the writer's tail for one record: the survival note, then the lines `--advice-survival` asks for.
func finish(sh *shared, cmd *command, mu *sync.Mutex) int {
	if cmd.Survive == nil {
		return cmd.Code
	}
	s := cmd.Survive
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	path, surv := sh.updateSurvival(s)
	if s.Want {
		name := ""
		if path != "" {
			name = path[strings.LastIndex(path, "/")+1:]
		}
		lines := report.SurvivalLines(report.SurvivalLinesIn{Pairs: surv.Pairs, OK: surv.OK, NoteSet: path != "", NoteName: name}).Lines
		if len(lines) > 0 {
			text := strings.Join(lines, "\n") + "\n"
			cmd.Text += text
			fmt.Fprint(os.Stdout, text)
		}
	}
	return cmd.Code
}

// batch lints every record named in LIST (one path per line) in one process: N workers, one writer.
// Output: for each record, in list order, `==> PATH exit=CODE` and its stdout+stderr.
func batch(env corpus.Env, list string) int {
	data, err := os.ReadFile(list)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[adr-lint] could not run: "+err.Error())
		return 2
	}
	var paths []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			paths = append(paths, l)
		}
	}
	sh := newShared(env)
	argLists := make([][]string, len(paths))
	for k := range paths {
		argLists[k] = []string{paths[k]}
	}
	ix := openIndexed(env, argLists)
	n := runtime.NumCPU()
	if e := os.Getenv("ADR_LINT_WORKERS"); e != "" {
		fmt.Sscan(e, &n)
	}
	jobs := make(chan int)
	cmds := make(chan command)
	var wg sync.WaitGroup
	for w := 0; w < n; w++ { // the workers: query side only, one command per record
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range jobs {
				t0 := time.Now()
				var c command
				if v, ok := ix.hit(argLists[k]); ok {
					c = v.command(k)
				} else if ix != nil {
					c = ix.lint(lintIn{Args: argLists[k], Key: k})
				} else {
					c = sh.lint(lintIn{Args: argLists[k], Key: k})
				}
				recordDone(paths[k], t0)
				cmds <- c
			}
		}()
	}
	go func() {
		for k := range paths {
			jobs <- k
		}
		close(jobs)
		wg.Wait()
		close(cmds)
	}()
	// the one writer: owns stdout and the survival note, releases commands in key order
	pending := map[int]command{}
	next, worst := 0, 0
	for c := range cmds {
		pending[c.Key] = c
		for {
			cur, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			var mu *sync.Mutex
			code := finishQuiet(sh, &cur, mu)
			fmt.Fprintf(os.Stdout, "==> %s exit=%d\n%s", paths[next], code, cur.Text)
			if code > worst {
				worst = code
			}
			next++
		}
	}
	ix.save()
	return worst // the worst record decides, as one run per record would
}

// finishQuiet is finish without printing: batch prints the record's whole text itself.
func finishQuiet(sh *shared, cmd *command, _ *sync.Mutex) int {
	if cmd.Survive == nil {
		return cmd.Code
	}
	sh.updateSurvival(cmd.Survive)
	return cmd.Code
}
