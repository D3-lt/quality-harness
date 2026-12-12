package hooks

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func leasePID(raw any, group bool) string {
	n, ok := raw.(float64)
	if !ok || !isInteger(n) || n <= 0 || n > math.MaxInt32 {
		return "unknown"
	}
	return checkPID(int(n), group)
}

func checkLiveness(lease *Obj) string {
	dead, unknown := false, runtime.GOOS == "windows" && strict(lease.Get("state"), "cleanup-unconfirmed")
	for _, key := range []string{"pid", "child", "group"} {
		if !lease.Has(key) {
			continue
		}
		switch leasePID(lease.Get(key), key == "group") {
		case "alive":
			return "alive"
		case "dead":
			dead = true
		default:
			unknown = true
		}
	}
	if dead && !unknown {
		return "dead"
	}
	return "unknown"
}

type checkTurn struct {
	held   *heldLease
	waited int64
}

func (t checkTurn) release() {
	if t.held == nil {
		return
	}
	if err := os.Remove(t.held.file); err != nil && !errors.Is(err, os.ErrNotExist) {
		checkNote("could not release the lease (%s); the check's own result stands.", errCode(err, err.Error()))
	} else if t.held.made {
		_ = os.Remove(filepath.Dir(t.held.file))
	}
}

// A blocked stderr may be why Wait is pending. Never write diagnostics
// to it, even if removing or marking the lease fails.
func (t checkTurn) finishPending(ran ProcessResult) {
	if t.held == nil {
		return
	}
	if ran.Ended {
		releaseLease(t.held)
		return
	}
	_ = t.updateLease("cleanup-unconfirmed", ran.PID)
}

func checkReadObject(file string) (*Obj, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	decoded, err := parseJSON(string(data))
	if err != nil {
		return nil, errors.New("it does not parse")
	}
	o, ok := decoded.(*Obj)
	if !ok {
		return nil, errors.New("it is not an object")
	}
	return o, nil
}

func (t checkTurn) mark(state string, child int) {
	if err := t.updateLease(state, child); err != nil {
		checkNote("could not mark the lease (%s); the check's own result stands.", errCode(err, err.Error()))
	}
}

func (t checkTurn) updateLease(state string, child int) error {
	if t.held == nil {
		return nil
	}
	own, err := checkReadObject(t.held.file)
	if err == nil {
		own.Set("state", state)
		if child > 0 {
			own.Set("child", child)
			if runtime.GOOS != "windows" {
				own.Set("group", child)
			}
		}
		err = publishLease(t.held.file, own)
	}
	return err
}

type checkNeighbor struct {
	name  string
	entry *Obj
}

func olderThan(file string, age time.Duration) bool {
	stat, err := os.Stat(file)
	return err == nil && time.Since(stat.ModTime()) > age
}

func (t checkTurn) neighbors() ([]checkNeighbor, error) {
	dir := filepath.Dir(t.held.file)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var live, unknown []checkNeighbor
	for _, d := range entries {
		file := filepath.Join(dir, d.Name())
		if !strings.HasSuffix(d.Name(), ".json") || file == t.held.file {
			continue
		}
		o, _ := checkReadObject(file)
		switch checkLiveness(o) {
		case "alive":
			state := o.Get("state")
			if nullish(state) {
				state = "running"
			}
			live = append(live, checkNeighbor{d.Name(), O("pid", o.Get("pid"), "command", o.Get("command"), "root", o.Get("root"), "start", o.Get("start"), "state", state)})
			continue
		case "unknown":
			if !olderThan(file, 24*time.Hour) {
				unknown = append(unknown, checkNeighbor{d.Name(), O("pid", orNull(o.Get("pid")), "command", orNull(o.Get("command")), "unknown", true)})
				continue
			}
		}
		if !d.IsDir() {
			if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
	}
	return append(live, unknown...), nil
}

func (t checkTurn) look(prefix string) any {
	if t.held == nil {
		return nil
	}
	seen, err := t.neighbors()
	if err != nil {
		checkNote("could not read the leases (%s), so no neighbour is named.", errCode(err, err.Error()))
		return nil
	}
	out := make([]any, 0, len(seen))
	for _, other := range seen {
		e := other.entry
		if isTrue(e.Get("unknown")) {
			checkNote("%srunning beside a lease it could not read as ended or live: unknown: %s", prefix, other.name)
		} else {
			checkNote("%srunning beside %s (pid %s, since %s, in %s)", prefix, jsString(e.Get("command")), jsString(e.Get("pid")), jsString(e.Get("start")), jsString(e.Get("root")))
		}
		out = append(out, e)
	}
	return out
}

func (n checkNeighbor) earlierThan(own *Obj, name string) bool {
	ticket := func(o *Obj) float64 {
		start := dateParse(o.Get("start"))
		if math.IsNaN(start) {
			return 0
		}
		return start
	}
	a, b := ticket(n.entry), ticket(own)
	if a != b {
		return a < b
	}
	first, _ := n.entry.Get("pid").(float64)
	second, _ := own.Get("pid").(float64)
	if first != second {
		return first < second
	}
	return n.name < name
}

func clearAdmission(dir string) {
	_ = os.Remove(filepath.Join(dir, "pid"))
	_ = os.Remove(dir)
}

// Claim and publish under the same short-lived lock. Without this a later
// arrival could observe both contenders waiting and start beside the first.
func (t checkTurn) tryAdmit() (bool, error) {
	lock := filepath.Join(filepath.Dir(t.held.file), ".admission")
	pidFile := filepath.Join(lock, "pid")
	if err := os.Mkdir(lock, 0700); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return false, err
		}
		info, err := os.Lstat(lock)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() {
			return false, fmt.Errorf("%s is not a directory", lock)
		}
		raw, _ := os.ReadFile(pidFile)
		holder, _ := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
		if leasePID(holder, false) == "dead" || time.Since(info.ModTime()) > 30*time.Second {
			clearAdmission(lock)
		}
		return false, nil
	}
	defer clearAdmission(lock)
	if err := os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		return false, err
	}
	own, err := checkReadObject(t.held.file)
	if err != nil {
		return false, err
	}
	seen, err := t.neighbors()
	if err != nil {
		return false, err
	}
	for _, n := range seen {
		if !strict(n.entry.Get("state"), "waiting") || n.earlierThan(own, filepath.Base(t.held.file)) {
			return false, nil
		}
	}
	if err := publishLease(t.held.file, own.Set("state", "running")); err != nil {
		return false, err
	}
	return true, nil
}

func takeCheckTurn(root, command string, wait bool, stop <-chan os.Signal) (checkTurn, int) {
	state := "running"
	if wait {
		state = "waiting"
	}
	held, problem := takeLease(leaseDir(), "qh-check: "+command, root, state)
	turn := checkTurn{held: held}
	if problem != "" {
		checkNote("could not use the lease: %s; running without one.", problem)
	}
	if !wait || held == nil {
		return turn, 0
	}
	started := time.Now()
	limit := checkSeconds("QUALITY_HARNESS_WAIT_MAX_S", 1800)
	for {
		admitted, err := turn.tryAdmit()
		if err != nil {
			checkNote("could not wait for its turn (%s), so it runs now.", errCode(err, err.Error()))
			turn.mark("running", 0)
			return turn, 0
		}
		elapsed := time.Since(started)
		if admitted || elapsed >= limit {
			turn.waited = elapsed.Milliseconds()
			if admitted {
				checkNote("waited %s for its turn.", inSeconds(float64(turn.waited)))
			} else {
				checkNote("stopped waiting after %s (QUALITY_HARNESS_WAIT_MAX_S), and runs beside the rest.", inSeconds(float64(turn.waited)))
				turn.mark("running", 0)
			}
			return turn, 0
		}
		select {
		case sig := <-stop:
			turn.release()
			name, code := "SIGTERM", 143
			if sig == os.Interrupt {
				name, code = "SIGINT", 130
			}
			checkNote("stopped by %s while waiting its turn; the check did not run.", name)
			return turn, code
		case <-time.After(min(time.Second, limit-elapsed)):
		}
	}
}
