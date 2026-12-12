package hooks

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Each ledger reader treats a partial record, including the final newline,
// as lost evidence. Append the complete row in one write.
func appendCommandRow(file string, row *Obj) error {
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(stringify(row) + "\n")
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func inSeconds(ms float64) string { return fmt.Sprintf("%.1fs", ms/1000) }

func checkMillis(r any) float64 {
	return dateParse(dig(r, "after", "at")) - dateParse(dig(r, "before", "at"))
}

func (c checkRunner) reuse() bool {
	pass := passedAlready(c.root, c.command, c.prose)
	if pass == nil {
		return false
	}
	latest := pass.latest
	original := latest
	if id, ok := latest.Get("reusedFrom").(string); ok {
		original = pass.byID[id]
	}
	tree := pass.now.Get("tree")
	if c.landing != nil {
		// A prose carry must point back to a real pass. Reject an orphaned
		// reuse, a background/no-work report or a pass observed on another tip.
		if !sameObservation(pass.now, c.landing) || original == nil ||
			!strict(original.Get("command"), c.command) || !isTrue(original.Get("git")) ||
			checkEventName(original) != "check.passed" {
			return false
		}
		if !strict(dig(original, "after", "tree"), tree) &&
			(len(c.prose) == 0 || !sameProse(original.Get("prose"), c.prose) ||
				!strict(dig(original, "after", "codeTree"), pass.now.Get("codeTree"))) {
			return false
		}
	}
	viaProse := !strict(dig(latest, "after", "tree"), tree) && !strict(dig(original, "after", "tree"), tree)
	passedAt := dig(latest, "after", "at")
	passID := pass.id
	if original != nil {
		passID = original.Get("id")
	}
	var saved any
	took := ""
	if ms := checkMillis(latest); !math.IsNaN(ms) {
		saved = ms
		took = ", in " + inSeconds(ms)
	}
	row := O("id", randomUUID(), "at", isoNow(), "command", c.command, "tree", tree, "passId", passID, "passedAt", passedAt, "savedMs", saved)
	if viaProse {
		reused := c.proseReuse(pass)
		if !c.storeReuse(reused, pass.count) {
			return false
		}
		row.Set("viaProse", true).Set("at", isoNow())
		checkNote("only prose changed (%s), so the pass at %s%s (`%s`) stands for this tree — not run again; recorded as a reuse of %s. The tree without the prose covers no ignored file, environment or service; `qh-check --again` runs it.", strings.Join(c.prose, ", "), jsString(passedAt), took, c.command, jsString(reused.Get("reusedFrom")))
	} else {
		checkNote("already passed on this tree at %s%s (`%s`) — not run again. A tree hash covers no ignored file, environment or service; `qh-check --again` runs it.", jsString(passedAt), took, c.command)
	}
	if err := appendCommandRow(filepath.Join(stateDir(c.root), "skips.jsonl"), row); err != nil {
		checkNote("the skip could not be recorded (%s).", errCode(err, err.Error()))
	}
	return true
}

func (c checkRunner) proseReuse(pass *passedAlreadyResult) *Obj {
	orig := pass.latest
	from := orig.Get("reusedFrom")
	if nullish(from) {
		from = pass.id
	}
	return O("id", randomUUID(), "at", isoNow(), "git", true, "command", c.command, "origin", orig.Get("origin"),
		"before", pass.now.Clone().Set("at", dig(orig, "before", "at")), "after", pass.now.Clone().Set("at", dig(orig, "after", "at")),
		"exit", float64(0), "signal", nil, "verdict", orig.Get("verdict"), "cores", orig.Get("cores"), "contended", orig.Get("contended"),
		"beside", nil, "besideAtEnd", nil, "waitedMs", 0, "prose", c.prose, "reusedFrom", from)
}

// A concurrent failure must supersede the decision to reuse a pass. If a
// writer got in first, retract this row and run the actual check (ADR-094).
func (c checkRunner) storeReuse(row *Obj, expected int) bool {
	file := filepath.Join(stateDir(c.root), "checks.jsonl")
	err := appendCommandRow(file, row)
	if err == nil {
		var data []byte
		data, err = os.ReadFile(file)
		if err == nil {
			n := 0
			for line := range strings.SplitSeq(string(data), "\n") {
				if jsTrim(line) == "" {
					continue
				}
				if n == expected {
					v, e := parseJSON(line)
					if e == nil && strict(get(v, "id"), row.Get("id")) {
						return true
					}
					break
				}
				n++
			}
			err = errors.New("ELEDGER")
		}
		retract := row.Clone().Set("id", randomUUID()).Set("at", isoNow()).Set("exit", nil).Set("verdict", "unproven").Set("retracts", row.Get("id"))
		retract.Delete("reusedFrom")
		if e := appendCommandRow(file, retract); e != nil {
			checkNote("the prose reuse could not be retracted either (%s); `qh-check --again` writes the row that decides.", errCode(e, e.Error()))
		}
	}
	checkNote("the prose reuse could not be relied on (%s), so the check runs.", errCode(err, err.Error()))
	return false
}

func (c checkRunner) recordBaseline(row *Obj, bound bool) {
	if err := appendCommandRow(c.recordPath(), row); err != nil {
		checkNote("the baseline could not be recorded (%s).", errCode(err, err.Error()))
		return
	}
	said := strOr(row.Get("verdict"))
	if !bound {
		said = "unbound, since the tree was not that tree before and after the run"
	}
	checkNote("baseline of `%s` on %s: %s.", c.command, c.baseline[:12], said)
}

func keepCheckOutput(directory, id, output string) (string, error) {
	dir := filepath.Join(directory, "outputs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	own := id + ".log"
	if err := os.WriteFile(filepath.Join(dir, own), []byte(output), 0600); err != nil {
		return "", err
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	type oldOutput struct {
		name string
		at   time.Time
	}
	var older []oldOutput
	for _, d := range list {
		if d.Name() == own || d.IsDir() || !strings.HasSuffix(d.Name(), ".log") {
			continue
		}
		info, err := d.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		older = append(older, oldOutput{d.Name(), info.ModTime()})
	}
	slices.SortFunc(older, func(a, b oldOutput) int {
		if cmp := b.at.Compare(a.at); cmp != 0 {
			return cmp
		}
		return strings.Compare(b.name, a.name)
	})
	for _, file := range older[min(49, len(older)):] {
		if err := os.Remove(filepath.Join(dir, file.name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "outputs/" + own, nil
}

func (c checkRunner) recordPath() string {
	file := "checks.jsonl"
	if c.baseline != "" {
		file = "baseline.jsonl"
	} else if c.fast {
		file = "fast-checks.jsonl"
	}
	return filepath.Join(stateDir(c.root), file)
}

// A rerun may lose its final append. Supersede an earlier pass before
// launching, even if a different check finished while this one waited.
// Save the previous successful observation for the prose hint in this read.
func (c checkRunner) prepareCheck(before *Obj) (*Obj, error) {
	path := c.recordPath()
	match := matchesCheck(c.command, c.prose, before)
	var previous *Obj
	pass, err := latestRecordedPass(path, func(record *Obj) bool {
		if !c.fast && len(c.prose) == 0 && strict(record.Get("command"), c.command) && checkEventName(record) == "check.passed" {
			if _, ok := dig(record, "after", "head").(string); ok {
				previous, _ = record.Get("after").(*Obj)
			}
		}
		return match(record)
	})
	if err != nil {
		return nil, fmt.Errorf("could not read the previous checks (%s)", errCode(err, err.Error()))
	}
	if pass == nil {
		return previous, nil
	}
	row := O("id", randomUUID(), "at", isoNow(), "git", true, "command", c.command, "origin", c.origin,
		"before", before, "after", before, "verdict", "unproven", "exit", nil, "signal", nil, "retracts", pass.latest.Get("id"))
	if len(c.prose) > 0 {
		row.Set("prose", c.prose)
	}
	// ADR-081 runs the check even if Git observation failed. In that case
	// only a command-wide retraction can prevent an older pass reappearing.
	if !isTrue(before.Get("ok")) {
		row.Set("allTrees", true)
	}
	if err := appendCommandRow(path, row); err != nil {
		return nil, fmt.Errorf("could not supersede the previous pass (%s)", errCode(err, err.Error()))
	}
	return previous, nil
}

func (c checkRunner) recordRun(row *Obj, tail *checkTail) {
	path := c.recordPath()
	dir := filepath.Dir(path)
	verdict := strOr(row.Get("verdict"))
	if verdict != "passed" {
		if output, err := keepCheckOutput(dir, strOr(row.Get("id")), tail.output()); err != nil {
			checkNote("its output could not be kept (%s).", errCode(err, err.Error()))
		} else {
			row.Set("output", output)
		}
	}
	if err := appendCommandRow(path, row); err != nil {
		checkNote("the check ran, but its record could not be written (%s).", errCode(err, err.Error()))
		return
	}
	shown := relPath(c.root, path)
	if strings.HasPrefix(shown, "..") || filepath.IsAbs(shown) {
		shown = path
	}
	said := verdict + " in " + inSeconds(checkMillis(row))
	if sig := strOr(row.Get("signal")); sig != "" {
		said = "interrupted by " + sig + " before it finished, so there is no verdict"
	}
	checkNote("ran `%s` (%s) — %s; recorded in %s", c.command, c.origin, said, shown)
	if out := strOr(row.Get("output")); out != "" {
		checkNote("the tail of its output is kept as %s beside the record.", out)
	}
}
