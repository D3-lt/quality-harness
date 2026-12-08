package checksio

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"adrlint/report"
	"adrlint/textx"
)

var (
	jsTestFileRe = reMust(`(?i)\.(?:test|spec)\.[cm]?[jt]sx?$`)
	ownFileRe    = reMust(`(?m)^[`, sp, `]*(?:async[`, sp, `]+)?def[`, sp, `]+test_[\p{L}\p{N}_]+[`, sp, `]*\(|^[`, sp, `]*func[`, sp, `]+(?:Test|Fuzz)[\p{L}\p{N}_]*[`, sp, `]*\(|^[`, sp, `]*(?:it|test)[`, sp, `]*\(`)
)

// identifierTestName is IDENTIFIER_TEST_NAME `^[A-Za-z_][\w:.\-]*$`.
func identifierTestName(s string) bool {
	for i, r := range s {
		switch {
		case i == 0:
			if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
				return false
			}
		case !(textx.IsWord(r) || r == ':' || r == '.' || r == '-'):
			return false
		}
	}
	return s != ""
}

// npmScripts is npm_scripts(source): the string-valued keys of a top-level "scripts" object.
func npmScripts(source string) map[string]bool {
	var manifest map[string]json.RawMessage
	if json.Unmarshal([]byte(strings.TrimLeft(source, string(rune(0xfeff)))), &manifest) != nil {
		return nil
	}
	var scripts map[string]json.RawMessage
	if json.Unmarshal(manifest["scripts"], &scripts) != nil {
		return nil
	}
	out := map[string]bool{}
	for k, v := range scripts {
		var s string
		if string(v) != "null" && json.Unmarshal(v, &s) == nil { // null is no string: npm drops it
			out[k] = true
		}
	}
	return out
}

// testsRowRef is tests_row_ref(inf, name, rel): `T7.md:43`, or the file alone.
func testsRowRef(inf Task, name, rel string) string {
	for i, line := range splitlines(inf.Text) {
		if strings.Contains(line, "|") && strings.Contains(line, "`"+name+"`") && strings.Contains(line, "`"+rel+"`") {
			return fmt.Sprintf("%s:%d", inf.fileName(), i+1)
		}
	}
	return inf.fileName()
}

// unprovenTest is unproven_test (adr-lint 5171): a named test whose file could not be read to.
func unprovenTest(errs *report.Findings, inf Task, tid, name, rel string, done, frozen, undecodable bool) {
	why := "the lexer could not read the file as far as the test, past a `/` or a literal it cannot place, or could not bound the test's body. That is could-not-look, not absence; rewrite the construct it stopped at, or name a test it can read"
	if undecodable {
		why = "the file is not UTF-8 text, so it could not be read at all. That is could-not-look, not absence; save it as UTF-8"
	}
	message := fmt.Sprintf("%s: %s names `%s` in `%s`, and whether that file registers it is UNPROVEN: %s", testsRowRef(inf, name, rel), tid, name, rel, why)
	switch {
	case !done:
		errs.Advise(message)
	case frozen:
		errs.Advise("archived record: " + message + " — history, not a refusal")
	case errs.Demotion != "":
		errs.Advise(message + " [advisory: " + errs.Demotion + "]")
	default:
		errs.AppendEvidence(message)
	}
}

// TestsExistIn is check_tests_exist's input. Record is the repository-relative record path ("" for none).
type TestsExistIn struct {
	World  World
	Lookup TestLookup
	Tasks  []Task
	Readme string
	Record string
	Errors *report.Findings
	// RefuseSpecial is refuse_special for a file a row resolves to: it may end the run (exit 2) for a FIFO. Nil refuses nothing.
	RefuseSpecial func(abs string)
}

// TestsExistOut returns the collector.
type TestsExistOut struct{ Findings *report.Findings }

// CheckTestsExist is check_tests_exist (adr-lint 5196): a done task's Tests table must name tests that exist in the
// files it names. A file a row resolves to goes through RefuseSpecial first (refuse_special: a FIFO ends the run).
func CheckTestsExist(in TestsExistIn) TestsExistOut {
	errs := collector(in.Errors)
	w := in.World
	if in.Readme == "" || w.Root == "" {
		return TestsExistOut{Findings: errs}
	}
	tasks := newTaskSet(in.Tasks)
	frozen := in.Record != "" && w.recordIsFrozen(in.Record)
	done := map[string]bool{}
	for _, t := range claimedDoneIDs(in.Readme, tasks) {
		done[t] = true
	}
	reportedOutside := map[string]bool{}
	for _, tid := range evidencedTaskIDs(tasks, in.Readme) {
		inf, ok := tasks.get(tid)
		if !ok || inf.Human {
			continue
		}
		name0 := inf.fileName()
		for _, ref := range inf.Tests {
			name, rel := ref.Name, ref.Rel
			spaced := !identifierTestName(name) && jsTestFileRe.MatchString(rel)
			if !spaced && !identifierTestName(name) {
				continue
			}
			f, found := w.resolveTestFile(rel)
			if found && in.RefuseSpecial != nil {
				in.RefuseSpecial(f.Abs)
			}
			if spaced {
				if !found || f.IsDir {
					continue
				}
				source, readable := w.readTestSource(f)
				if !readable {
					unprovenTest(errs, inf, tid, name, rel, done[tid], frozen, true)
					continue
				}
				status := in.Lookup.Lookup(LookupIn{Kind: "title", Path: f.Rel, Name: name, Source: source}).Status
				switch status {
				case "unproven":
					unprovenTest(errs, inf, tid, name, rel, done[tid], frozen, false)
				case "missing":
					errs.Advise(fmt.Sprintf("%s: %s has passing acceptance evidence and its Tests table names the test title `%s` in `%s`, but no `it`/`test`/`describe` call in that file carries that exact title — so the row describes a test the acceptance run cannot have exercised. Either it was never written, or the table is stale after a rename; a sibling in that file fencing the same behaviour is what separates the two", testsRowRef(inf, name, rel), tid, name, rel))
				}
				continue
			}
			if found && f.IsDir {
				errs.Append(fmt.Sprintf("%s: %s names `%s` for `%s`, but that is a DIRECTORY — a Tests row must name the file the test lives in", name0, tid, rel, name))
				continue
			}
			if !found {
				if leavesTheTree(rel) {
					if !reportedOutside[rel] {
						reportedOutside[rel] = true
						errs.Advise(fmt.Sprintf("%s: %s's Tests table names `%s`, which points OUTSIDE this repository, so this check did NOT run for it — whether those tests exist is unproven here, not disproven. If the code lives in another repository, say which one in the task, and verify it there.", name0, tid, rel))
					}
					continue
				}
				errs.Append(fmt.Sprintf("%s: %s has passing acceptance evidence and its Tests table names `%s` for `%s`, and that path names no file in the repo — so the row points nowhere. Whether the behaviour is fenced ELSEWHERE is unproven here: a file that was planned and never created is not the same finding as a test that was deleted, so search for the behaviour before treating this as a coverage gap", testsRowRef(inf, name, rel), tid, rel, name))
				continue
			}
			source, readable := w.readTestSource(f)
			if !readable {
				unprovenTest(errs, inf, tid, name, rel, done[tid], frozen, true)
				continue
			}
			base := pathName(f.Abs)
			if (name == pyStem(base) || name == base) && w.namesItsOwnFile(in.Lookup, f, source) {
				continue
			}
			if base == "package.json" && npmScripts(source)[name] {
				continue
			}
			status := in.Lookup.Lookup(LookupIn{Kind: "body", Path: f.Rel, Name: name, Source: source}).Status
			switch status {
			case "unproven":
				unprovenTest(errs, inf, tid, name, rel, done[tid], frozen, false)
			case "missing":
				errs.Append(fmt.Sprintf("%s: %s has passing acceptance evidence and its Tests table names `%s` in `%s`, but that file contains no executable definition with that name — so the row describes a test the acceptance run cannot have exercised. Either the test was never written, or the table is stale after a rename. The question that separates the two is whether a sibling IN THAT SAME FILE fences the same behaviour: if one does, name it; if none does, this is a coverage gap, not a rename", testsRowRef(inf, name, rel), tid, name, rel))
			}
		}
	}
	return TestsExistOut{Findings: errs}
}

// namesItsOwnFile is names_its_own_file's second half: the file registers a test (on the lexer's view for JavaScript).
func (w World) namesItsOwnFile(lookup TestLookup, f testFile, source string) bool {
	view := source
	if jsSuffixes[strings.ToLower(pySuffix(pathName(f.Abs)))] {
		view = lookup.Lookup(LookupIn{Kind: "view", Path: f.Rel, Source: source}).View
	}
	return ownFileRe.MatchString(view)
}

var _ = utf8.Valid
