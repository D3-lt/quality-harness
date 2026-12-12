package hooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	testsUnknown = "whether a test file was removed since the last pass is not known"
	testsReason  = "A test that passed is removed only with its reason: say why in the commit message, or restore it."
)

type checkInventory struct {
	files, tests    *Obj
	named           map[string]*checkTests
	unread, unnamed map[string]bool
}

func missingCheckFile(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func scanCheckTests(root string) *checkInventory {
	list := git(30*time.Second, nil, "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if list.err != nil || list.status != 0 {
		return nil
	}
	now := &checkInventory{O(), O(), map[string]*checkTests{}, map[string]bool{}, map[string]bool{}}
	for file := range strings.SplitSeq(list.stdout, "\x00") {
		if !isCheckTestFile(file) || now.files.Has(file) || !filepath.IsLocal(file) {
			continue
		}
		path := filepath.Join(root, file)
		// Untracked pipes and devices are not test inputs we can safely read.
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			if !missingCheckFile(err) {
				now.unread[file] = true
			}
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			if !missingCheckFile(err) {
				now.unread[file] = true
			}
			continue
		}
		text := string(data)
		now.files.Set(file, sha256Hex(text))
		if names := checkTestNames(file, text); names != nil {
			now.named[file] = names
			now.tests.Set(file, O("run", names.run, "skip", names.skip))
		} else if checkJSFile.MatchString(file) || strings.HasSuffix(file, ".go") || strings.HasSuffix(file, ".py") {
			now.unnamed[file] = true
		}
	}
	return now
}

var checkFileHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

func priorCheckTests(last *Obj) (map[string]*checkTests, bool) {
	if last.Get("head") != nil && !checkTreeHash.MatchString(strOr(last.Get("head"))) {
		return nil, false
	}
	files, ok := last.Get("files").(*Obj)
	if !ok {
		return nil, false
	}
	for _, name := range files.Keys() {
		if !filepath.IsLocal(name) || strings.ContainsRune(name, 0) || !checkFileHash.MatchString(strOr(files.Get(name))) {
			return nil, false
		}
	}
	if last.Has("count") {
		for _, kind := range []string{"passed", "skipped"} {
			n := dig(last, "count", kind)
			if !isSafeInteger(n) || n.(float64) < 0 {
				return nil, false
			}
		}
	}
	if !last.Has("tests") {
		return nil, true
	}
	tests, ok := last.Get("tests").(*Obj)
	if !ok {
		return nil, false
	}
	found := make(map[string]*checkTests)
	for _, file := range tests.Keys() {
		run, rOK := proseList(dig(tests, file, "run"))
		skip, sOK := proseList(dig(tests, file, "skip"))
		if !rOK || !sOK {
			return nil, false
		}
		found[file] = &checkTests{run, skip}
	}
	return found, true
}

// Test names can repeat. Compare multisets so one skipped twin does not
// account for every occurrence of the name in this file.
func minusCheckNames(from, less []string) []string {
	left := map[string]int{}
	for _, name := range less {
		left[name]++
	}
	var out []string
	for _, name := range from {
		if left[name] > 0 {
			left[name]--
		} else {
			out = append(out, name)
		}
	}
	return out
}

func (n *checkTests) all() []string {
	if n == nil {
		return nil
	}
	return slices.Concat(n.run, n.skip)
}

func showCheckNames(names []string) string {
	quoted := make([]string, min(10, len(names)))
	for i := range quoted {
		quoted[i] = "`" + names[i] + "`"
	}
	if len(names) > 10 {
		quoted = append(quoted, fmt.Sprintf("+%d more", len(names)-10))
	}
	return strings.Join(quoted, ", ")
}

func (now *checkInventory) testChanges(last *Obj, before map[string]*checkTests) []string {
	moved := map[string]bool{}
	for file, names := range now.named {
		for _, name := range minusCheckNames(names.all(), before[file].all()) {
			moved[name] = true
		}
	}
	blind := false
	for file := range now.unnamed {
		if !strict(dig(last, "files", file), now.files.Get(file)) {
			blind = true
		}
	}
	var fewer, skipped []string
	for _, file := range now.tests.Keys() {
		current, prior := now.named[file], before[file]
		if prior == nil || current == nil || strict(dig(last, "files", file), now.files.Get(file)) {
			continue
		}
		if delta := len(prior.all()) - len(current.all()); !blind && delta > 0 {
			gone := slices.DeleteFunc(minusCheckNames(prior.all(), current.all()), func(name string) bool { return moved[name] })
			if len(gone) > 0 {
				fewer = append(fewer, fmt.Sprintf("`%s` (%d fewer; not there now: %s)", file, delta, showCheckNames(gone)))
			}
		}
		stopped := minusCheckNames(prior.run, current.run)
		newlySkipped := minusCheckNames(current.skip, prior.skip)
		var changed []string
		for _, name := range newlySkipped {
			if i := slices.Index(stopped, name); i >= 0 {
				stopped = slices.Delete(stopped, i, i+1)
				changed = append(changed, name)
			}
		}
		if len(changed) > 0 {
			skipped = append(skipped, fmt.Sprintf("`%s`: %s", file, showCheckNames(changed)))
		}
	}
	var lines []string
	add := func(label string, items []string) {
		if len(items) == 0 {
			return
		}
		joined := strings.Join(items[:min(10, len(items))], "; ")
		if len(items) > 10 {
			joined += fmt.Sprintf("; +%d more file(s)", len(items)-10)
		}
		lines = append(lines, label+": "+joined+". "+testsReason)
	}
	add("fewer tests than at the last pass of this check, and the missing ones did not move", fewer)
	add("tests the last pass of this check ran are skipped in place now", skipped)
	return lines
}

func (now *checkInventory) compare(root string, last *Obj, prior map[string]*checkTests, head any, counted *Obj) string {
	if !strict(last.Get("head"), head) {
		old, ok := last.Get("head").(string)
		current, currentOK := head.(string)
		if !ok || !currentOK {
			return ""
		}
		r := git(30*time.Second, nil, "-C", root, "merge-base", "--is-ancestor", old, current)
		if r.err != nil || (r.status != 0 && r.status != 1) {
			return testsUnknown + ": git could not say whether the last pass's commit is history of this one."
		}
		if r.status == 1 {
			return ""
		}
	}
	previous := last.Get("files").(*Obj)
	moved := map[string]bool{}
	var added, gone []string
	for _, name := range now.files.Keys() {
		if !previous.Has(name) {
			added = append(added, name)
			moved[strOr(now.files.Get(name))] = true
		}
	}
	slices.Sort(added)
	unsure := 0
	for _, name := range previous.Keys() {
		if now.files.Has(name) {
			continue
		}
		_, err := os.Stat(filepath.Join(root, name))
		if !now.unread[name] && missingCheckFile(err) {
			if !moved[strOr(previous.Get(name))] {
				gone = append(gone, name)
			}
			continue
		}
		// An ignored or unreadable file is not known gone. Keep it for next time.
		now.files.Set(name, previous.Get(name))
		if n := dig(last, "tests", name); !nullish(n) {
			now.tests.Set(name, n)
		}
		if now.unread[name] || err != nil {
			unsure++
		}
	}
	var lines []string
	if len(gone) > 0 {
		slices.Sort(gone)
		line := fmt.Sprintf("%d test file(s) the last pass of this check ran with are gone, and none moved: %s. %s", len(gone), showCheckNames(gone), testsReason)
		if len(added) > 0 {
			line += " New test files since that pass: " + showCheckNames(added) + "; one that is a moved file with edits loses nothing."
		}
		lines = append(lines, line)
	}
	if prior != nil {
		lines = append(lines, now.testChanges(last, prior)...)
	}
	if len(lines) == 0 && counted != nil && last.Has("count") {
		passed := counted.Get("passed").(float64)
		lastPassed := dig(last, "count", "passed").(float64)
		if passed < lastPassed {
			line := fmt.Sprintf("fewer tests passed than at the last pass of this check, and no removal above accounts for it: %.0f passed, against %.0f at that pass", passed, lastPassed)
			if extra := counted.Get("skipped").(float64) - dig(last, "count", "skipped").(float64); extra > 0 {
				line += fmt.Sprintf(", and %.0f more skipped", extra)
			}
			lines = append(lines, line+". "+testsReason)
		}
	}
	if unsure > 0 {
		lines = append(lines, fmt.Sprintf("%s for %d test file(s) the disk could not be asked about.", testsUnknown, unsure))
	}
	return strings.Join(lines, " ")
}

func (c checkRunner) removedTestsLine(row, counted *Obj) string {
	file := filepath.Join(stateDir(c.root), "passed-tests.json")
	key := "full " + c.command
	if c.fast {
		key = "fast " + c.command
		counted = nil
	}
	state, err := checkReadObject(file)
	if errors.Is(err, os.ErrNotExist) {
		state, err = O(), nil
	}
	last, _ := state.Get(key).(*Obj)
	var prior map[string]*checkTests
	if err == nil && state.Has(key) {
		var ok bool
		prior, ok = priorCheckTests(last)
		if !ok {
			err = errors.New("its entry for this check is not one qh-check writes")
		}
	}
	now := scanCheckTests(c.root)
	if now == nil {
		return testsUnknown + ": git could not list the working tree's files, so this pass's test files are not kept either."
	}
	head := orNull(dig(row, "after", "head"))
	line := ""
	if err != nil {
		state = O()
		line = fmt.Sprintf("%s: passed-tests.json could not be read (%s); this pass's test files are kept in its place.", testsUnknown, errCode(err, err.Error()))
	} else {
		if last != nil {
			line = now.compare(c.root, last, prior, head, counted)
		}
		if fresh, e := checkReadObject(file); e == nil {
			state = fresh
		}
	}
	kept := O("id", row.Get("id"), "at", dig(row, "after", "at"), "head", head, "files", now.files, "tests", now.tests)
	if counted != nil {
		kept.Set("count", counted)
	}
	// Use the same atomic JSON publication and Windows retries as the lease.
	if err = os.MkdirAll(filepath.Dir(file), 0700); err == nil {
		err = publishLease(file, state.Set(key, kept))
	}
	if err != nil {
		if line != "" {
			line += " "
		}
		line += "This pass's test files could not be kept (" + errCode(err, err.Error()) + ")."
	}
	return line
}
