package hooks

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type workNextRun func(root string, args []string, input []byte, timeout time.Duration, limit int) (code int, stdout, stderr string)

type workCapture struct {
	text  strings.Builder
	limit int
}

func (out *workCapture) Write(data []byte) (int, error) {
	if len(data) > out.limit-out.text.Len() {
		n, _ := out.text.Write(data[:out.limit-out.text.Len()])
		return n, io.ErrShortWrite
	}
	return out.text.Write(data)
}

// Re-enter the running executable so a timeout can stop adr-next and all its
// children. Never look for tools in the project or the caller's PATH.
func workRunNext(root string, args []string, input []byte, timeout time.Duration, limit int) (int, string, string) {
	executable, err := os.Executable()
	if err != nil {
		return -1, "", ""
	}
	stdout, stderr := workCapture{limit: limit}, workCapture{limit: limit}
	result := RunBounded(Process{Name: executable, Args: append([]string{"adr-next"}, args...), Dir: root, Stdin: bytes.NewReader(input), Stdout: &stdout, Stderr: &stderr, Timeout: timeout})
	if result.WaitPending {
		return -1, "", ""
	}
	if result.Err != nil {
		result.Code = -1
	}
	return result.Code, stdout.text.String(), stderr.text.String()
}

func workBatchTimeout() time.Duration {
	n, err := strconv.ParseFloat(dcJSTrim(os.Getenv("QUALITY_HARNESS_BATCH_MS")), 64)
	if err == nil && n > 0 && n <= math.MaxInt32 && math.Trunc(n) == n {
		return time.Duration(n) * time.Millisecond
	}
	return 30 * time.Second
}

// The budget is stated in bytes on the wire, including possible CRLF expansion.
func workFrameCost(s string) int { return len(s) + strings.Count(s, "\n") }

// Only complete, in-order, correctly addressed frames are reusable, including
// when the batch timed out. A warning or an oversized reply is retried alone.
func workBatchedAnswers(root string, dirs []string, run workNextRun) map[string]string {
	answers := map[string]string{}
	var sent []string
	for _, dir := range dirs {
		if utf8.ValidString(dir) {
			sent = append(sent, dir)
		}
	}
	if len(sent) < 2 {
		return answers
	}
	input, _ := json.Marshal(sent)
	_, raw, stderr := run(root, []string{"--batch"}, input, workBatchTimeout(), 256<<20)
	outside := workFrameCost(stderr)
	for i, dir := range sent {
		line, rest, whole := strings.Cut(raw, "\n")
		if !whole {
			break
		}
		raw = rest
		var frame map[string]any
		if json.Unmarshal([]byte(line), &frame) != nil || frame["i"] != float64(i) || frame["dir"] != dir {
			break
		}
		status, hasStatus := frame["status"].(float64)
		warned, hasWarned := frame["warned"].(bool)
		out, hasOut := frame["stdout"].(string)
		err, hasErr := frame["stderr"].(string)
		if !hasStatus || math.Trunc(status) != status || !hasWarned || !hasOut || !hasErr {
			break
		}
		if warned || status != 0 && status != 3 || workFrameCost(out)+workFrameCost(err)+outside >= 512<<10 {
			continue
		}
		answers[dir] = out
	}
	return answers
}

type workAnswerTask struct {
	Path       string   `json:"path"`
	Duplicate  []string `json:"duplicate"`
	Unreadable bool     `json:"unreadable"`
	Decision   bool     `json:"awaiting_decision"`
	Unproven   string   `json:"unproven"`
}
type workAnswer struct {
	Ready   []workAnswerTask `json:"ready"`
	Done    []workAnswerTask `json:"done"`
	Blocked []workAnswerTask `json:"blocked"`
	Stopped []workAnswerTask `json:"stopped"`
}
type workReadiness struct {
	ready, unproven, decisions []string
	done, listed, unreadable   map[string]bool
	notes                      map[string]string
}

func workResolve(root, file string) string {
	if filepath.IsAbs(file) {
		return filepath.Clean(file)
	}
	return filepath.Join(root, file)
}

func workReadinessFrom(root string, files []string, allowed map[string]bool, run workNextRun) workReadiness {
	state := workReadiness{done: map[string]bool{}, listed: map[string]bool{}, unreadable: map[string]bool{}, notes: map[string]string{}}
	var dirs []string
	for _, file := range files {
		if allowed[file] {
			dirs = append(dirs, filepath.Dir(file))
		}
	}
	dirs = dcOrdered(dirs)
	sort.Slice(dirs, func(i, j int) bool { return utf16Less(dirs[i], dirs[j]) })
	batched := workBatchedAnswers(root, dirs, run)
	for _, dir := range dirs {
		raw, ok := batched[dir]
		if !ok {
			code, out, _ := run(root, []string{dir, "--json"}, nil, time.Minute, 1<<20)
			if code == 0 || code == 3 {
				raw = out
			}
		}
		var answer workAnswer
		if json.Unmarshal([]byte(raw), &answer) != nil || answer.Ready == nil {
			state.unproven = append(state.unproven, dir)
			continue
		}
		uncertain := false
		for _, task := range answer.Stopped {
			if task.Unreadable {
				state.unreadable[workResolve(root, task.Path)] = true
			}
			if task.Unreadable || task.Duplicate != nil {
				uncertain = true
			} else if task.Decision {
				if file := workResolve(root, task.Path); allowed[file] {
					state.decisions = append(state.decisions, file)
				}
			}
		}
		if uncertain {
			state.unproven = append(state.unproven, dir)
		}
		for _, bucket := range [][]workAnswerTask{answer.Ready, answer.Done, answer.Blocked, answer.Stopped} {
			for _, task := range bucket {
				file := workResolve(root, task.Path)
				if task.Duplicate == nil {
					state.listed[file] = true
				} else {
					for _, duplicate := range task.Duplicate {
						state.listed[workResolve(root, duplicate)] = true
					}
				}
				if task.Unproven != "" {
					state.notes[file] = task.Unproven
				}
			}
		}
		for _, task := range answer.Done {
			state.done[workResolve(root, task.Path)] = true
		}
		for _, task := range answer.Ready {
			file := workResolve(root, task.Path)
			if allowed[file] {
				state.ready = append(state.ready, file)
			}
		}
	}
	return state
}
