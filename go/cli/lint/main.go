package lint

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"adrlint/corpus"
	"adrlint/inputs"
	"adrlint/report"
)

// ReadOnly runs the query without saving an index, a profile or an advice
// survival note. The MCP tools may inspect a caller's corpus but never write it.
func ReadOnly(args []string) int {
	cmd := newShared(corpus.Real{}).lint(lintIn{Args: args})
	fmt.Fprint(os.Stdout, cmd.Out)
	fmt.Fprint(os.Stderr, cmd.Err)
	return cmd.Code
}

// Main runs adr-lint for one invocation of the CLI.
func Main(args []string) int {
	env := corpus.Real{}
	defer profiling()()
	if len(args) == 2 && args[0] == "--batch" {
		return batch(env, args[1])
	}
	return Single(args, os.Stdout, os.Stderr)
}

// Single also lets edit hooks run a single check with both streams captured.
func Single(args []string, stdout, stderr io.Writer) int {
	return single(args, stdout, stderr).Code
}

func single(args []string, stdout, stderr io.Writer) command {
	env := corpus.Real{}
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
	fmt.Fprint(stdout, out)
	fmt.Fprint(stderr, errText)
	cmd.Code = finish(sh, &cmd, stdout)
	ix.save()
	return cmd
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
func finish(sh *shared, cmd *command, out io.Writer) int {
	if cmd.Survive == nil {
		return cmd.Code
	}
	s := cmd.Survive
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
			fmt.Fprint(out, text)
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
	if len(paths) > 1 {
		// The index records the logical Git questions, independent of how many
		// blobs we can read together from a single tree.
		env = inputs.NewBatchGit(env, paths)
	}
	sh := newShared(env)
	argLists := make([][]string, len(paths))
	for k := range paths {
		argLists[k] = []string{paths[k]}
	}
	ix := openIndexed(env, argLists)
	n := runtime.GOMAXPROCS(0)
	if e := os.Getenv("ADR_LINT_WORKERS"); e != "" {
		fmt.Sscan(e, &n)
	}
	n = min(len(paths), max(1, n))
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
	var notes []*survive
	next, worst := 0, 0
	for c := range cmds {
		pending[c.Key] = c
		for {
			cur, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			if cur.Survive != nil {
				notes = append(notes, cur.Survive)
			}
			code := cur.Code
			fmt.Fprintf(os.Stdout, "==> %s exit=%d\n%s", paths[next], code, cur.Text)
			if code > worst {
				worst = code
			}
			next++
		}
	}
	sh.updateBatch(notes)
	ix.save()
	return worst // the worst record decides, as one run per record would
}

// Batch mode never prints survival counts. Fold consecutive records for
// the same note together, preserving order across worktrees and aliases.
func (sh *shared) updateBatch(notes []*survive) {
	var batch report.RecordSurvivalBatchIn
	batch.Env = sh.env.Env
	var lastStart string
	for _, s := range notes {
		if s.Start != lastStart || batch.Path == "" {
			note := report.SurvivalPath(report.SurvivalPathIn{Env: sh.env, Start: s.Start})
			if !note.OK {
				continue
			}
			if batch.Path != note.Path {
				if len(batch.Updates) != 0 {
					report.RecordSurvivalBatch(batch)
				}
				batch.Path = note.Path
				batch.Updates = nil
			}
			lastStart = s.Start
		}
		batch.Updates = append(batch.Updates, report.SurvivalUpdate{Key: s.Key, Messages: s.Advice})
	}
	if len(batch.Updates) != 0 {
		report.RecordSurvivalBatch(batch)
	}
}
