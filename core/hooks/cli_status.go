package hooks

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const statusStaleMS = 15 * 60 * 1000

// RunStatuslineCLI emits at most one segment. A status bar is redrawn
// frequently, so malformed input and missing state must be silent.
func RunStatuslineCLI(args []string) int {
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") {
		fmt.Println("Usage: statusline < status.json\nRead a session_id and workspace.current_dir or cwd on stdin. Print the session, CI and checkout status when available.")
		return 0
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return 0
	}
	input, err := parseJSON(string(data))
	if err != nil {
		return 0
	}
	if segment := statusSegment(input, nowMs()); segment != "" {
		fmt.Println(segment)
	}
	return 0
}

func statusSegment(input any, now float64) string {
	cwd := strOr(dig(input, "workspace", "current_dir"))
	if cwd == "" {
		cwd = strOr(get(input, "cwd"))
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	value := statusReading(cwd, strOr(get(input, "session_id")))
	token := renderStatus(value, now)
	ci, branch := statusBranch(cwd, now)
	if token == "" && ci == "" {
		return ""
	}
	if token == "" {
		ci = "QH " + ci
	}
	var load string
	cores := float64(runtime.NumCPU())
	if avg, ok := sampleCheckLoad().(float64); ok && avg > cores {
		load = fmt.Sprintf("load %.2f×", math.Ceil(avg/cores*100)/100)
	}
	return statusJoin(token, ci, branch, statusFlight(cwd, now), load)
}

func statusJoin(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " · ")
}

func statusAge(ms float64) string {
	seconds := math.Max(0, math.Round(ms/1000))
	switch {
	case seconds < 60:
		return jsNumber(seconds) + "s"
	case seconds < 3600:
		return jsNumber(math.Round(seconds/60)) + "m"
	default:
		return jsNumber(math.Round(seconds/3600)) + "h"
	}
}

func statuslineCache(session string) string {
	return filepath.Join(os.TempDir(), "quality-harness-status-"+sha256Hex(session)[:32])
}

// A session may visit several worktrees. Even a missing log belongs only
// to this checkout. Keep warm renders to metadata, without reading the log.
func statusLogKey(file string) string {
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return sha256Hex(file) + ":absent"
	}
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		info, err = os.Stat(file)
	}
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	// Older renders could certify a pass despite a newer unobserved check.
	return fmt.Sprintf("v2:%s:%d:%d:%d:%o", sha256Hex(file), fileInode(info), info.Size(), info.ModTime().UnixNano(), info.Mode().Perm())
}

func statusReading(cwd, session string) *Obj {
	if session == "" {
		return nil
	}
	// Resolve the log without spawning git. Check discovery only runs on a
	// cache miss, while the age is recomputed for every render.
	file := filepath.Join(stateDirSpawn(cwd, false), "sessions", unsafeSessionChars.ReplaceAllString(session, "_")+".jsonl")
	key := statusLogKey(file)
	if key == "" {
		return O("kind", "could-not-look")
	}
	cache := statuslineCache(session)
	if cached, err := checkReadObject(cache); err == nil && strict(cached.Get("key"), key) {
		value, _ := cached.Get("value").(*Obj)
		return value
	}
	named := checkCommandOrigin(cwd, nil)
	check := named.command
	log := readEventLog(file)
	var value *Obj
	for i := len(log.E) - 1; i >= 0; i-- {
		if truthy(get(log.E[i], "observation")) {
			value = observedStatus(log, i, check)
			break
		}
	}
	if value == nil && logIncomplete(log) {
		return O("kind", "could-not-look")
	}
	if value == nil && check != "" {
		value = O("kind", "unknown", "check", check, "observedAtMs", nil)
	}
	// A lookup failure may recover without any log activity. Also avoid
	// publishing a reading under the key of a log that moved as we read it.
	if named.origin == "unproven" || named.origin == "unreadable" || strict(get(value, "kind"), "could-not-look") || statusLogKey(file) != key {
		return value
	}
	stored := O("key", key, "value", nil)
	if value != nil {
		stored.Set("value", value)
	}
	_ = publishLease(cache, stored)
	return value
}

func observedStatus(log Log, index int, check string) *Obj {
	entry := log.E[index]
	obs := get(entry, "observation")
	began := sessionBaseline(log.E)
	var since any
	for _, e := range log.E {
		if strict(get(e, "event"), "check.passed") {
			since = get(e, "startedAt")
		}
	}
	start, hasStart := since.(string)
	count, uncovered := 0, false
	for i, e := range log.E {
		if !strict(get(e, "event"), "file.written") {
			continue
		}
		if at, ok := get(e, "at").(string); ok && hasStart && at <= start {
			continue
		}
		count++
		if isFalse(get(e, "observable")) || i > index {
			uncovered = true
		}
	}
	var latest any
	if isTrue(get(obs, "ok")) {
		carry := carryFor(log, "", get(obs, "codeTree"), get(obs, "prose"))
		latest = latestCheckFor(log, get(obs, "tree"), carry)
	}
	checked := strict(get(latest, "event"), "check.passed")
	kind := "unverified"
	switch {
	case !isTrue(get(obs, "ok")) || logIncomplete(log):
		kind = "could-not-look"
	case uncovered:
	case checked:
		kind = "checked"
	case count == 0 && isTrue(dig(began, "observation", "ok")) && strict(get(obs, "tree"), dig(began, "observation", "tree")):
		kind = "nothing"
	}
	var at any
	if ms := dateParse(get(entry, "at")); !math.IsNaN(ms) {
		at = ms
	}
	return O("kind", kind, "count", float64(count), "check", reviewOptional(check),
		"inferred", checked && strict(get(latest, "origin"), "inferred"), "late", kind == "nothing" && isTrue(get(began, "late")), "observedAtMs", at)
}

func renderStatus(value *Obj, now float64) string {
	if value == nil {
		return ""
	}
	if strict(value.Get("kind"), "unknown") {
		return "QH ? unknown"
	}
	age := ""
	if at, ok := value.Get("observedAtMs").(float64); ok {
		age = "last observed " + statusAge(now-at) + " ago"
		if now-at > statusStaleMS {
			return "QH ? " + age
		}
	}
	token := ""
	switch strOr(value.Get("kind")) {
	case "could-not-look":
		token = "QH ? could not look"
	case "unverified":
		token = "QH ✗ unverified"
		if n, ok := value.Get("count").(float64); ok && n > 0 {
			token = "QH ✗ " + jsNumber(n) + " unverified"
		}
	case "checked":
		token = "QH ✓ checked"
		if isTrue(value.Get("inferred")) {
			token += " (inferred check)"
		}
	case "nothing":
		if !truthy(value.Get("check")) {
			return ""
		}
		token = "QH · nothing edited"
		if isTrue(value.Get("late")) {
			token += " since watching began"
		}
	default:
		return ""
	}
	return statusJoin(token, age)
}

func statusBranch(cwd string, now float64) (ci, branch string) {
	home := findGitDir(cwd)
	if home == "" {
		return "", ""
	}
	cache, err := checkReadObject(filepath.Join(home, bsSnapshotFile))
	if err != nil || !bsUsableCache(cache, now) {
		return "", ""
	}
	age := now - cache.Get("at").(float64)
	if age > statusStaleMS {
		return fmt.Sprintf("CI ? (%.0fm old)", math.Round(age/60000)), ""
	}
	state := cache.Get("state")
	if !isTrue(get(state, "looked")) {
		return "CI ?", ""
	}
	ci = renderStatusCI(get(state, "ci"))
	key := bsSnapshotKey(home)
	if key == nil || !strict(cache.Get("key"), key) {
		return ci, ""
	}
	count := func(prop, prefix string) string {
		n := get(state, prop)
		if !isSafeInteger(n) || n.(float64) <= 0 {
			return ""
		}
		return prefix + jsNumber(n.(float64))
	}
	drift := strings.TrimSpace(count("ahead", "↑") + " " + count("behind", "↓"))
	return ci, statusJoin(drift, count("unreviewed", "!rev "))
}

func renderStatusCI(ci any) string {
	if !truthy(get(ci, "looked")) {
		return "CI ?"
	}
	if !strict(get(ci, "status"), "completed") {
		return "CI …"
	}
	if strict(get(ci, "conclusion"), "success") {
		return "CI ✓"
	}
	failed, _ := get(ci, "failed").([]any)
	unread := 0
	for _, job := range failed {
		if strings.HasSuffix(strOr(job), " — jobs not read") {
			unread++
		}
	}
	out := "CI ✗"
	if n := len(failed) - unread; n > 0 {
		out += fmt.Sprintf(" %d job(s)", n)
	}
	if unread > 0 {
		out += fmt.Sprintf(" +%d unread", unread)
	}
	return out
}

var (
	inFlightCheck    = regexp.MustCompile(`^qh-check\b`)
	inFlightMutation = regexp.MustCompile(`^mutate\.mjs\b`)
)

func statusCanonical(path string) string {
	// Resolve links before collapsing "..", as the filesystem does.
	if resolved, err := nativeRealpath(path); err == nil {
		return resolvePath(resolved)
	}
	return canonicalFile(resolvePath(path))
}

// Unlike check admission, rendering never removes a stale or unreadable lease.
func statusFlight(cwd string, now float64) string {
	here := statusCanonical(cwd)
	home := findGitDir(here)
	dir := leaseDir()
	entries, _ := os.ReadDir(dir)
	for _, file := range entries {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		lease, err := checkReadObject(filepath.Join(dir, file.Name()))
		if err != nil {
			continue
		}
		path, ok := lease.Get("root").(string)
		if !ok || (leasePID(lease.Get("pid"), false) != "alive" && leasePID(lease.Get("child"), false) != "alive") {
			continue
		}
		root := statusCanonical(path)
		relative := relPath(root, here)
		if strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) || findGitDir(root) != home {
			continue
		}
		what := "run"
		switch command := strOr(lease.Get("command")); {
		case strict(lease.Get("state"), "waiting"):
			what = "waiting"
		case inFlightCheck.MatchString(command):
			what = "check"
		case inFlightMutation.MatchString(command):
			what = "campaign"
		}
		if at := dateParse(lease.Get("start")); !math.IsNaN(at) {
			what += " " + statusAge(now-at)
		}
		return "⧗ " + what
	}
	return ""
}
