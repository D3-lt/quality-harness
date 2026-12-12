package verify

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/D3-lt/quality-harness/core/hooks"
)

type lease struct {
	ID  string `json:"id"`
	PID int    `json:"pid"`
}

type liveness int

const (
	unknown liveness = iota
	living
	dead
)

func dataDir() string {
	if dir := os.Getenv("CLAUDE_PLUGIN_DATA"); dir != "" {
		return dir
	}
	return os.TempDir()
}
func backgroundFiles(task string) (string, string) {
	base := filepath.Join(dataDir(), "adr-verify-background-"+hash(resolved(task))[:16])
	return base + ".json", base + ".log"
}
func readLease(path string) lease {
	data, err := readFile(path)
	var owner lease
	if err != nil || json.Unmarshal(data, &owner) != nil {
		return lease{}
	}
	return owner
}
func releaseLease(path, id string) {
	if id != "" && readLease(path).ID == id {
		_ = os.Remove(path)
	}
}

func claimLease(path, id string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	for range 2 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if os.IsExist(err) {
			held := readLease(path)
			if held.PID > 0 && pidState(held.PID) == dead {
				releaseLease(path, held.ID)
				continue
			}
			if held.ID == "" {
				held.ID = "unknown"
			}
			return fmt.Errorf("a background run (%s) is already running for this task, so a second one is not started. Its row is written when it ends; if it is dead, remove %s.", held.ID, path)
		}
		if err != nil {
			return err
		}
		err = json.NewEncoder(f).Encode(lease{ID: id, PID: os.Getpid()})
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
		}
		return err
	}
	return fmt.Errorf("could not take the background lease %s: it kept reappearing.", path)
}

func (v *run) startBackground() int {
	path, log := backgroundFiles(v.task)
	var nonce [4]byte
	rand.Read(nonce[:])
	id := fmt.Sprintf("%x", nonce)
	if err := claimLease(path, id); err != nil {
		return v.fail("%v", err)
	}
	pid, err := v.launchBackground(id, path, log)
	if err != nil {
		releaseLease(path, id)
		fmt.Fprintf(v.errOut, "[adr-verify] could not run: the background run did not start — %s\n", osReason(err))
		return 4
	}
	fmt.Fprintf(v.out, "[adr-verify] BACKGROUND run %s started (pid %d) for %s: the fence runs once, detached, bounded by %ds, and its row is written into the task's ## Verification Log when it ends. Its end line is in %s. A second --background on this task is refused until then.\n", id, pid, v.name, int64(v.fenceTimeout()/time.Second), log)
	return 0
}

func (v *run) launchBackground(id, path, log string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	args := []string{"adr-verify", resolved(v.task), "--background-run", id, "--cwd", v.cwd}
	if steps := v.opts["--steps"]; steps != "" {
		args = append(args, "--steps", steps)
	}
	// The freshly opened log cannot follow a link left at a predictable
	// temporary path. An older log is replaced only after taking the lease.
	if err := atomicWrite(log, nil, 0600); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(log, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	reader, writer, err := os.Pipe()
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	defer writer.Close()
	cmd := exec.Command(exe, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = reader, out, out
	pid, err := hooks.StartDetached(cmd)
	if err != nil {
		return 0, err
	}
	// A very fast child must not remove the parent's claim just before the
	// parent publishes its PID, leaving a phantom lease after the run.
	data, err := json.Marshal(lease{ID: id, PID: pid})
	if err == nil {
		err = atomicWrite(path, data, 0600)
	}
	if err == nil {
		_, err = writer.Write([]byte{1})
	}
	return pid, err
}

func takeHandoff(path, id string) bool {
	held := readLease(path)
	if id == "" || held.ID != id || (held.PID != os.Getpid() && held.PID != os.Getppid()) {
		return false
	}
	var ready [1]byte
	if _, err := io.ReadFull(os.Stdin, ready[:]); err != nil || ready[0] != 1 {
		return false
	}
	return readLease(path) == (lease{ID: id, PID: os.Getpid()})
}

func treeFingerprint(dir string) string {
	head, ok := git(dir, "rev-parse", "-q", "--verify", "HEAD")
	if !ok || head == "" {
		return ""
	}
	diff := hooks.RunBounded(hooks.Process{Name: "git", Args: []string{"-C", dir, "diff", "HEAD", "--binary", "--no-ext-diff"}, Env: append(os.Environ(), "GIT_OPTIONAL_LOCKS=0"), Timeout: 120 * time.Second})
	if diff.Err != nil || diff.Code != 0 || diff.Left {
		return ""
	}
	return head + hash(diff.Stdout)
}

func (v *run) runBackground() int {
	before := treeFingerprint(v.cwd)
	started := time.Now()
	p := v.runFence(v.cwd, v.cmd, v.fenceTimeout(), nil, nil)
	elapsed := time.Since(started).Round(time.Millisecond).Milliseconds()
	var note string
	switch {
	case p.TimedOut:
		tree := "its process tree was killed"
		if !p.Ended {
			tree = "its process tree was NOT confirmed killed"
		}
		note = fmt.Sprintf("[adr-verify] TIMED OUT: the fence did not finish within %ds (%s). Not a pass, and not a verdict about the code.", int64(v.timeout/time.Second), tree)
		p.Code = 124
	case p.Err != nil:
		return v.unrun(p.Err)
	case before == "" || treeFingerprint(v.cwd) != before:
		note = "[adr-verify] UNPROVEN: HEAD or a tracked file changed while the fence ran, or git could not read the tree at either end, so it did not run on one observed tree. Recorded as a failure, never as passed; run it again on a quiet tree."
	case p.Left || !p.Ended:
		note = leftRunning
	}
	if note != "" {
		if p.Code == 0 {
			p.Code = 1
		}
		p.Stderr += "\n" + note
	}
	if code := v.readTask(); code != 0 {
		return code
	}
	original := v.text
	v.today = time.Now().Format(time.DateOnly)
	code := v.recordRun(p, elapsed, gitSHA(v.cwd))
	if v.text != original {
		fmt.Fprintf(v.out, "[adr-verify] BACKGROUND run %s ended: exit %d, the row is in %s.\n", v.opts["--background-run"], code, v.name)
	}
	return code
}
