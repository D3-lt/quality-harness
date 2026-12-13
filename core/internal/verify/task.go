package verify

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	checksio "adrlint/checks/io"
	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/grammar/rows"
	"adrlint/recordfs"
	"adrlint/textx"
	"github.com/D3-lt/quality-harness/core/hooks"
)

const configName = ".quality-harness.json"

func normalize(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}
func decode(data []byte) string       { return normalize(corpus.DecodeReplace(data)) }
func splitlines(text string) []string { return textx.Splitlines(textx.SplitlinesIn{Text: text}).Lines }
func readFile(path string) ([]byte, error) {
	r, err := (corpus.Real{}).ReadFile(corpus.ReadFileIn{Path: path})
	return r.Data, err
}
func osReason(err error) string { return recordfs.OSReason(recordfs.OSReasonIn{Err: err}).Text }
func homeShown(path string) string {
	return recordfs.HomeShown(recordfs.HomeShownIn{Env: corpus.Real{}, Path: path}).Text
}
func hash(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }
func resolved(path string) string {
	p, err := (corpus.Real{}).Resolve(corpus.ResolveIn{Path: path})
	if err != nil {
		return filepath.Clean(path)
	}
	return p.Path
}
func pathKey(path string) string {
	key := resolved(path)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	return key
}
func under(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}
func from(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}
func relative(path, dir string) string {
	if rel, err := filepath.Rel(resolved(dir), resolved(path)); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}
func gitRoot(dir string) string {
	return recordfs.GitRoot(recordfs.GitRootIn{Env: corpus.Real{}, Dir: dir}).Root
}

// A read-only probe must not take git's optional index lock. Keep git's
// original bytes for fingerprints and worktree overlays.
func git(dir string, args ...string) (string, bool) {
	out, _, ok := observeGit(dir, args...)
	return out, ok
}

func observeGit(dir string, args ...string) (string, string, bool) {
	command := append([]string{"-C", dir}, args...)
	p := hooks.RunBounded(hooks.Process{Name: "git", Args: command, Env: append(os.Environ(), "GIT_OPTIONAL_LOCKS=0"), Timeout: 30 * time.Second})
	return p.Stdout, p.Stderr, p.Err == nil && p.Code == 0 && !p.Left
}
func gitSays(dir string, args ...string) string {
	s, ok := git(dir, args...)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}
func gitSHA(dir string) string {
	sha := gitSays(dir, "rev-parse", "--short", "HEAD")
	if sha == "" {
		return "no-git"
	}
	if strings.TrimSpace(gitSays(dir, "status", "--porcelain")) != "" {
		return sha + "*"
	}
	return sha
}
func shaFits(line, format string) bool {
	sha := rows.RowSha(rows.RowShaIn{Row: line})
	return rows.ShaFits(rows.ShaFitsIn{Sha: sha.Sha, HasSha: sha.Found, Format: format}).Fits
}
func objectFormat(dir string) string {
	return (checksio.World{Env: corpus.Real{}, Root: dir}).ObjectFormat()
}
func (v *run) couldNotRead(path string, err error) int {
	fmt.Fprintf(v.errOut, "[adr-verify] could not run: %s — %s\n", homeShown(path), osReason(err))
	return 4
}

func (v *run) readTask() int {
	data, err := readFile(v.task)
	if os.IsNotExist(err) {
		return v.fail("task file not found: %s", v.task)
	}
	if err != nil {
		return v.couldNotRead(v.task, err)
	}
	v.text = decode(data)
	return v.validateTask()
}

func (v *run) validateTask() int {
	duplicate := grammar.RepeatedHeadings(grammar.RepeatedHeadingsIn{Text: v.text}).Headings
	if len(duplicate) > 0 {
		heading, verb := "heading", "appears"
		if len(duplicate) > 1 {
			heading, verb = "headings", "appear"
		}
		return v.fail("%s: the %s ## %s %s more than once. A task has one of each section; with two, the fence this gate would run and the log it would write into are whichever came last, and a reader cannot tell which that was. Merge them and re-run.", v.name, heading, strings.Join(duplicate, ", ## "), verb)
	}
	if f := grammar.UnterminatedFence(grammar.UnterminatedFenceIn{Text: v.text}); f.Open {
		return v.fail("%s: the code fence opened at line %d (%s) is never closed, so every heading after it reads as text to this gate and to every other. Close the fence and re-run; nothing was run or written.", v.name, f.Line, strings.TrimSpace(f.Opener))
	}
	if lines := grammar.ConflictMarkers(grammar.ConflictMarkersIn{Text: v.text}).Lines; len(lines) > 0 {
		var nums []string
		for _, n := range lines {
			nums = append(nums, strconv.Itoa(n))
		}
		return v.fail("%s: unresolved merge-conflict markers at lines %s. Resolve the merge and re-run; nothing was run or written.", v.name, strings.Join(nums, ", "))
	}
	return 0
}

var (
	stepTag = regexp.MustCompile(`\[(S[1-9]\d*)\]`)
	stepID  = regexp.MustCompile(`^S[1-9]\d*$`)
)

func (v *run) checkSteps() int {
	lines, _ := section(v.text, "Ordered Steps")
	steps := map[string]bool{}
	for _, m := range stepTag.FindAllStringSubmatch(strings.Join(lines, "\n"), -1) {
		steps[m[1]] = true
	}
	raw := v.opts["--steps"]
	var malformed, unknown []string
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if !stepID.MatchString(id) {
			malformed = append(malformed, "'"+id+"'")
		}
		if !steps[id] {
			unknown = append(unknown, id)
		}
	}
	if len(malformed) > 0 {
		return v.fail("--steps '%s' is not a comma-separated list of step ids: %s is not of the form S<n>.", raw, strings.Join(malformed, ", "))
	}
	if len(steps) == 0 {
		return v.fail("--steps '%s' but %s declares no [S<n>] identities in its ## Ordered Steps — there is nothing for the ids to be checked against. Give the steps stable identities first (ADR-018).", raw, v.name)
	}
	if len(unknown) > 0 {
		var names []string
		for id := range steps {
			names = append(names, id)
		}
		slices.SortFunc(names, func(a, b string) int {
			if len(a) != len(b) {
				return len(a) - len(b)
			}
			return strings.Compare(a, b)
		})
		return v.fail("--steps names %s, which %s does not declare. Its Ordered Steps declare %s. A run may only claim a step the task already names.", strings.Join(unknown, ", "), v.name, strings.Join(names, ", "))
	}
	return 0
}

func durationFits(seconds int) bool {
	return int64(seconds) <= (math.MaxInt64-int64(5*time.Minute))/int64(time.Second)
}

func (v *run) fenceTimeout() time.Duration {
	if v.timeout > 0 {
		return v.timeout
	}
	v.timeout = 1800 * time.Second
	positive := func(raw string) bool {
		seconds, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || seconds <= 0 || !durationFits(seconds) {
			return false
		}
		v.timeout = time.Duration(seconds) * time.Second
		return true
	}
	if positive(os.Getenv("QUALITY_HARNESS_FENCE_TIMEOUT")) {
		return v.timeout
	}
	dir := gitRoot(".")
	if dir == "" {
		return v.timeout
	}
	data, err := readFile(filepath.Join(dir, configName))
	if os.IsNotExist(err) {
		return v.timeout
	}
	var config map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err != nil || !json.Valid(data) || decoder.Decode(&config) != nil || config == nil {
		fmt.Fprintf(v.errOut, "[adr-verify] %s could not be read; the fence timeout stays 1800s\n", configName)
		return v.timeout
	}
	if value := config["fenceTimeout"]; value != nil && !positive(fmt.Sprint(value)) {
		fmt.Fprintf(v.errOut, "[adr-verify] %s: fenceTimeout=%v is not a positive number of seconds; the fence timeout stays 1800s\n", configName, value)
	}
	return v.timeout
}
