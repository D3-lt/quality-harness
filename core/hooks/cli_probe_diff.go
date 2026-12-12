package hooks

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

// Compare only the fields each installation observed. In particular, no
// answer from a reader does not mean every item in its old answer vanished.
type probeComparison struct {
	before, after probeMap
	scrub         func(string) string
	lines         []string
}

func (d *probeComparison) say(s string, args ...any) {
	if len(args) != 0 {
		s = fmt.Sprintf(s, args...)
	}
	d.lines = append(d.lines, probeOneLine(d.scrub(s)))
}

func (d *probeComparison) has(name string, b, a probeMap, key string) bool {
	_, left := b[key]
	_, right := a[key]
	if left && !right {
		d.say("after lacks " + name)
	}
	if !left && right {
		d.say("before lacks " + name)
	}
	return left && right
}

var probeNotChecked = regexp.MustCompile(`\bNOT checked\b|\bcould not (?:be )?(?:listed|read|checked|run|look)\b`)

func (d *probeComparison) elements(name string, was, now []string) {
	// Preserve report order and suppress duplicates.
	only := func(mark string, list, other []string) {
		seen := map[string]bool{}
		for _, s := range other {
			seen[s] = true
		}
		for _, s := range list {
			if seen[s] {
				continue
			}
			seen[s] = true
			line := name + ": " + mark + " " + s
			if strings.HasSuffix(name, " advice") && probeNotChecked.MatchString(line) {
				line += " — could-not-look: about this run, not the corpus; re-run before reading it as a change"
			}
			d.say(line)
		}
	}
	only("+", now, was)
	only("-", was, now)
}

func (d *probeComparison) set(name string, b, a probeMap, key, field string) {
	if d.has(name, b, a, key) {
		d.elements(name, probeStrings(b[key], field), probeStrings(a[key], field))
	}
}

func (d *probeComparison) lint() {
	if !d.has("adrLint", d.before, d.after, "adrLint") {
		return
	}
	oldKeys, was := probeIndex(d.before["adrLint"], "file")
	keys, now := probeIndex(d.after["adrLint"], "file")
	for _, file := range keys {
		b, a := was[file], now[file]
		name := "adrLint " + file
		verdict := probeShow(a["verdict"], "null")
		same := reflect.DeepEqual(b["verdict"], a["verdict"])
		switch {
		case b == nil:
			d.say("adrLint: + %s (%s)", file, verdict)
		case !same && (probeHasVerdict(b) || probeHasVerdict(a)):
			reason := ""
			if s := probeString(a["reason"]); s != "" {
				reason = " — " + s
			}
			d.say("%s: %s → %s%s", name, probeShow(b["verdict"], "null"), verdict, reason)
		case !reflect.DeepEqual(b["reason"], a["reason"]):
			d.say("%s: %s, reason changed — %s", name, verdict, probeShow(a["reason"], "(none)"))
		}
		if b != nil && same {
			d.set(name+" advice", b, a, "advice", "")
			d.elements(name+" unproven", probeStrings(b["unproven"], ""), probeStrings(a["unproven"], ""))
		}
	}
	for _, file := range oldKeys {
		if now[file] == nil {
			d.say("adrLint: - %s (was %s)", file, probeShow(was[file]["verdict"], "null"))
		}
	}
}

func probePairs(values any, id, detail string) []string {
	out := []string{}
	for _, v := range probeArray(values) {
		e := probeObject(v)
		out = append(out, probeShow(e[id], "null")+" ("+probeShow(e[detail], "null")+")")
	}
	return out
}

func (d *probeComparison) provenance() {
	b, a := probeObject(d.before["probe"]), probeObject(d.after["probe"])
	if d.has("probe.readers", b, a, "readers") {
		old := probeShow(probeObject(b["readers"])["sha256"], "null")
		fresh := probeShow(probeObject(a["readers"])["sha256"], "null")
		if old != fresh {
			d.say("readers: %.12s… → %.12s…", old, fresh)
		}
	}
	if d.has("probe.native", b, a, "native") {
		left, right := probeObject(b["native"]), probeObject(a["native"])
		for _, k := range []string{"look", "sources", "sha256", "asset", "at", "run"} {
			if !reflect.DeepEqual(left[k], right[k]) {
				d.say("native %s: %s → %s", k, probeShow(left[k], "unknown"), probeShow(right[k], "unknown"))
			}
		}
	}
}

func (d *probeComparison) records() {
	for _, key := range []string{"undecided", "records"} {
		if !d.has(key, d.before, d.after, key) {
			continue
		}
		oldKeys, was := probeIndex(d.before[key], "file")
		keys, now := probeIndex(d.after[key], "file")
		d.elements(key, oldKeys, keys)
		for _, file := range keys {
			b, a := was[file], now[file]
			if b == nil {
				continue
			}
			if key == "undecided" {
				if !reflect.DeepEqual(b["reason"], a["reason"]) {
					d.say("undecided %s: reason changed — %s", file, probeShow(a["reason"], "(none)"))
				}
			} else if d.scrub(probeShow(b["status"], "null")) != d.scrub(probeShow(a["status"], "null")) {
				d.say("records %s status: %s → %s", file, probeShow(b["status"], "(none)"), probeShow(a["status"], "(none)"))
			}
		}
	}
}

func (d *probeComparison) work() {
	b, a := probeObject(d.before["workNext"]), probeObject(d.after["workNext"])
	for _, k := range []string{"ready", "unbacked", "readinessUnproven", "unmarkedArchives", "readyButClaimedDone", "underUndecided", "retirable", "unprovenSpecs", "uncoveredReadySpecs"} {
		d.set("workNext."+k, b, a, k, "")
	}
	if d.has("workNext.next.id", b, a, "next") {
		left, right := probeObject(b["next"])["id"], probeObject(a["next"])["id"]
		if !reflect.DeepEqual(left, right) {
			d.say("workNext.next.id: %s → %s", probeShow(left, "null"), probeShow(right, "null"))
		}
	}
	d.set("workNext.notRead", b, a, "notRead", "file")
}

func (d *probeComparison) state() {
	b, a := probeObject(d.before["adrState"]), probeObject(d.after["adrState"])
	d.set("adrState.governingNothing", b, a, "governingNothing", "file")
	const field = "danglingSupersession"
	if d.has("adrState."+field, b, a, field) {
		d.elements("adrState."+field, probePairs(b[field], "id", "status"), probePairs(a[field], "id", "status"))
	}
}

func (d *probeComparison) next() {
	if !d.has("adrNext", d.before, d.after, "adrNext") {
		return
	}
	oldKeys, was := probeIndex(d.before["adrNext"], "tasksDir")
	keys, now := probeIndex(d.after["adrNext"], "tasksDir")
	d.elements("adrNext", oldKeys, keys)
	for _, dir := range keys {
		b, a := was[dir]["ready"], now[dir]["ready"]
		if b != nil && a != nil {
			d.elements("adrNext "+dir+" ready", probeStrings(b, "id"), probeStrings(a, "id"))
		}
	}
}

func probeSlowerMark(before, after probeMap) string {
	_, left := before["load"]
	_, right := after["load"]
	if !left && !right {
		return ""
	}
	var busy, unknown []string
	for i, report := range []probeMap{before, after} {
		side := []string{"before", "after"}[i]
		load := probeObject(report["load"])
		raw, _ := load["cores"].(float64)
		cores := int(raw)
		switch checkContention(load["start"], load["end"], cores) {
		case nil:
			unknown = append(unknown, side)
		case true:
			high := max(load["start"].(float64), load["end"].(float64))
			busy = append(busy, fmt.Sprintf("the %s run had load %s on %d cores", side, shownLoad(high, cores), cores))
		}
	}
	if len(busy) > 0 {
		return " — unattributable: " + strings.Join(busy, ", ")
	}
	if len(unknown) > 0 {
		suffix := " run"
		if len(unknown) > 1 {
			suffix += "s"
		}
		return " — load unknown for the " + strings.Join(unknown, " and ") + suffix + ", so this may be the machine"
	}
	return ""
}

func (d *probeComparison) timings() {
	d.has("load", d.before, d.after, "load")
	if !d.has("timings", d.before, d.after, "timings") {
		return
	}
	key := func(r probeMap) string {
		name := probeString(r["reader"])
		if target := probeString(r["target"]); target != "" {
			name += " " + target
		}
		return name
	}
	was := map[string]float64{}
	for _, v := range probeArray(d.before["timings"]) {
		entry := probeObject(v)
		if ms, ok := entry["ms"].(float64); ok {
			was[key(entry)] = ms
		}
	}
	mark := probeSlowerMark(d.before, d.after)
	for _, v := range probeArray(d.after["timings"]) {
		entry := probeObject(v)
		old, known := was[key(entry)]
		ms, ok := entry["ms"].(float64)
		if ok && known && ms >= old*2 && ms-old >= 1000 {
			d.say("slower: %s %s → %s ms%s", key(entry), jsNumber(old), jsNumber(ms), mark)
		}
	}
}

func probeDiff(before, after probeMap, scrub func(string) string) []string {
	d := probeComparison{before: before, after: after, scrub: scrub}
	looked := probeLooked(before) && probeLooked(after)
	if looked && !probeComparable(before, after) {
		d.say("corpora differ (%s → %s): not compared", strings.Join(probeStrings(before["corpora"], ""), ", "), strings.Join(probeStrings(after["corpora"], ""), ", "))
		return d.lines
	}
	if before["look"] != "ok" || after["look"] != "ok" {
		suffix := "not compared"
		if looked {
			suffix = "counts not compared; adr-lint verdicts compared over the records both runs read"
		}
		d.say("look: %s → %s: %s", probeShow(before["look"], "undefined"), probeShow(after["look"], "undefined"), suffix)
		partial := func(r probeMap) []string {
			return probePairs(probeObject(r["workNext"])["partialBecause"], "file", "reason")
		}
		d.elements("partialBecause", partial(before), partial(after))
		d.elements("undecided", probeStrings(before["undecided"], "file"), probeStrings(after["undecided"], "file"))
		d.elements("couldNotRun", probeStrings(before["couldNotRun"], "reader"), probeStrings(after["couldNotRun"], "reader"))
		if looked {
			d.lint()
		}
		return d.lines
	}
	absent := map[string]bool{}
	for _, key := range []string{"workNext", "adrState"} {
		if (before[key] == nil) != (after[key] == nil) {
			absent[key] = true
			side := "before"
			if after[key] == nil {
				side = "after"
			}
			d.say("%s: %s has no answer from this reader (see couldNotRun), so its fields are not compared", key, side)
		}
	}
	d.provenance()
	for _, group := range []struct {
		name string
		keys []string
	}{
		{"workNext", []string{"records", "accepted", "tasks", "tasksNotOnDisk", "tasksUninspected", "specs"}},
		{"adrState", []string{"read", "governing", "contested"}},
	} {
		if absent[group.name] {
			continue
		}
		b, a := probeObject(before[group.name]), probeObject(after[group.name])
		for _, k := range group.keys {
			name := group.name + "." + k
			if d.has(name, b, a, k) && !reflect.DeepEqual(b[k], a[k]) {
				d.say("%s: %s → %s", name, probeShow(b[k], "null"), probeShow(a[k], "null"))
			}
		}
	}
	for _, k := range []string{"platform", "node", "python", "go"} {
		b, left := probeObject(before["probe"])[k]
		a, right := probeObject(after["probe"])[k]
		if left && right && !reflect.DeepEqual(b, a) {
			d.say("environment: %s %s → %s", k, probeShow(b, "null"), probeShow(a, "null"))
		}
	}
	d.records()
	if !absent["workNext"] {
		d.work()
	}
	if !absent["adrState"] {
		d.state()
	}
	d.next()
	d.lint()
	d.set("couldNotRun", before, after, "couldNotRun", "reader")
	if probeObservedWork(probeObject(before["workNext"])) && probeObservedWork(probeObject(after["workNext"])) && probeArray(before["disagreements"]) != nil && probeArray(after["disagreements"]) != nil {
		d.set("disagreements", before, after, "disagreements", "task")
	}
	if d.has("sessionStart", before, after, "sessionStart") && before["sessionStart"] != nil && after["sessionStart"] != nil {
		d.elements("SessionStart", probeStrings(probeObject(before["sessionStart"])["lines"], ""), probeStrings(probeObject(after["sessionStart"])["lines"], ""))
	}
	d.timings()
	if len(d.lines) == 0 {
		return []string{"nothing changed"}
	}
	return d.lines
}
