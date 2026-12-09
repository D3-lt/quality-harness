package next

import (
	"fmt"
	"path/filepath"
	"strings"

	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/recordfs"
)

// Where the tasks are and who owns them (adr-next 1278-1313, 1340-1454, 1505-1571).

// resolveTasksDir is resolve_tasks_dir: the tasks directory a caller meant, "" for None.
func (r *run) resolveTasksDir(target string) string {
	if r.isDir(target) {
		if nested := pyJoin(target, "tasks"); r.isDir(nested) {
			return nested
		}
		return target
	}
	if !r.isFile(target) {
		return ""
	}
	parent, stem := pyParent(target), pyStem(pyName(target))
	for _, c := range []string{pyJoin(parent, "tasks"), pyJoin(pyJoin(parent, stem), "tasks")} {
		if r.isDir(c) {
			return c
		}
	}
	owns, ok := recordNumber(stem, false)
	if !ok {
		return ""
	}
	list, err := r.env.ListDir(corpus.ListDirIn{Path: parent})
	if err != nil {
		return ""
	}
	for _, e := range list.Entries {
		sibling := pyJoin(parent, e.Name)
		if !r.isDir(sibling) || (e.Name != stem && r.isFile(pyJoin(parent, e.Name+".md"))) {
			continue
		}
		if theirs, ok := recordNumber(e.Name, false); ok && theirs == owns && r.isDir(pyJoin(sibling, "tasks")) {
			return pyJoin(sibling, "tasks")
		}
	}
	return ""
}

// recordUndecided is record_undecided: nil when the Status is unknown, else whether it is not governing.
func recordUndecided(status string, found bool) *bool {
	if !found {
		return nil
	}
	v := rows.StatusKind(rows.WordIn{Value: status}).Kind != "governing"
	return &v
}

// owner is owning_record's answer: found, the Status (hasStatus false for None), and why a found owner gave none.
type owner struct {
	found     bool
	status    string
	hasStatus bool
	why       string
}

// owningRecord is owning_record(tasks_dir, record_dir); recordDir "" is None.
func (r *run) owningRecord(tasksDir, recordDir string) owner {
	var err error
	if recordDir != "" {
		recordDir, err = filepath.Abs(recordDir)
	} else {
		var abs string
		abs, err = filepath.Abs(tasksDir)
		recordDir = filepath.Dir(abs)
	}
	if err != nil || recordDir == filepath.Dir(recordDir) {
		return owner{}
	}
	name, up := filepath.Base(recordDir), filepath.Dir(recordDir)
	candidates := []string{withSuffix(recordDir, ".md"), pyJoin(recordDir, name+".md")}
	if list, err := r.env.ListDir(corpus.ListDirIn{Path: up}); err == nil {
		n := 0
		for _, e := range list.Entries {
			if n < 200 && strings.HasSuffix(pyLower(e.Name), ".md") {
				candidates = append(candidates, pyJoin(up, e.Name))
				n++
			}
		}
	}
	seen, why := false, ""
	because := func(s string) {
		if why == "" {
			why = s
		}
	}
	for _, c := range candidates {
		st, ok := r.stat(c)
		if !ok {
			continue
		}
		cname := pyName(c)
		if pyStem(cname) != name {
			mine, okMine := recordNumber(name, true)
			theirs, okTheirs := recordNumber(cname, false)
			if !(okMine && okTheirs && mine == theirs) {
				continue
			}
		}
		seen = true
		if !st.IsRegular {
			because("it is not a regular file")
			continue
		}
		data, err := r.env.ReadFile(corpus.ReadFileIn{Path: c})
		if err != nil {
			r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(c), osReason(err)))
			r.exit(1)
		}
		text := universalNewlines(corpus.DecodeReplace(data.Data))
		if strings.Contains(text, "\x00") {
			because("it holds a NUL byte, so it is not text")
			continue
		}
		if !recordfs.RecognisedAsRecord(recordfs.RecognisedIn{Env: r.env, Path: c, Text: text, Root: r.gitRoot(pyParent(c))}).OK {
			because("it is not recognised as a record")
			continue
		}
		if s := rows.RecordStatus(rows.StatusIn{Text: text}); s.Found {
			return owner{found: true, status: s.Value, hasStatus: true}
		}
		because("it has no Status line")
	}
	return owner{found: seen, why: why}
}

// corpusRecord is one record directory corpus_records found holding tasks.
type corpusRecord struct {
	dir, tasksDir string
	set           *taskSet
}

// unreadableRecord is one (name, why) corpus_records could not read.
type unreadableRecord struct{ name, why string }

// corpusRecords is corpus_records(target).
func (r *run) corpusRecords(target string) ([]corpusRecord, []unreadableRecord) {
	if !r.isDir(target) {
		return nil, nil
	}
	list, err := r.env.ListDir(corpus.ListDirIn{Path: target})
	if err != nil {
		return nil, []unreadableRecord{{pyName(target), osReason(err)}}
	}
	var read []corpusRecord
	var unreadable []unreadableRecord
	for _, e := range list.Entries {
		if strings.HasPrefix(e.Name, ".") {
			continue
		}
		child := pyJoin(target, e.Name)
		if !r.isDir(child) {
			continue
		}
		if _, err := r.env.ListDir(corpus.ListDirIn{Path: child}); err != nil {
			unreadable = append(unreadable, unreadableRecord{e.Name, osReason(err)})
			continue
		}
		tasksDir := r.resolveTasksDir(child)
		if tasksDir == "" {
			continue
		}
		if tasksDir != child {
			if _, err := r.env.ListDir(corpus.ListDirIn{Path: tasksDir}); err != nil {
				unreadable = append(unreadable, unreadableRecord{e.Name, osReason(err)})
				continue
			}
		}
		read = append(read, corpusRecord{child, tasksDir, r.loadDeferred(tasksDir)})
	}
	var found []corpusRecord
	var sets []*taskSet
	for _, c := range read {
		if r.finishAbsent(c.set); c.set.len() > 0 {
			found = append(found, c)
			sets = append(sets, c.set)
		}
	}
	r.settle(sets, true)
	return found, unreadable
}
