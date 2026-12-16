package next

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/recordfs"
)

// Where the tasks are and who owns them (adr-next 1278-1313, 1340-1454, 1505-1571).

// resolveTasksDir is resolve_tasks_dir: the tasks directory a caller meant, "" for None.
func (r *run) resolveTasksDir(target string) (string, error) {
	if r.isDir(target) {
		if nested := pyJoin(target, "tasks"); r.isDir(nested) {
			return nested, nil
		}
		return target, nil
	}
	if !r.isFile(target) {
		return "", nil
	}
	parent, stem := pyParent(target), pyStem(pyName(target))
	for _, c := range []string{pyJoin(parent, "tasks"), pyJoin(pyJoin(parent, stem), "tasks")} {
		if r.isDir(c) {
			return c, nil
		}
	}
	owns, ok := recordNumber(stem, false)
	if !ok {
		return "", nil
	}
	list, err := r.env.ListDir(corpus.ListDirIn{Path: parent})
	if err != nil {
		return "", err
	}
	for _, e := range list.Entries {
		sibling := pyJoin(parent, e.Name)
		if !r.isDir(sibling) || (e.Name != stem && r.isFile(pyJoin(parent, e.Name+".md"))) {
			continue
		}
		if theirs, ok := recordNumber(e.Name, false); ok && theirs == owns && r.isDir(pyJoin(sibling, "tasks")) {
			return pyJoin(sibling, "tasks"), nil
		}
	}
	return "", nil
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
	found      bool
	status     string
	hasStatus  bool
	why        string
	unreadable *unreadableRecord // missing status alone does not mean a failed read
}

// The explicit input may also be the owner. CI has already read its bytes.
type ownerCheck struct {
	ci   bool
	path string
	data corpus.ReadFileOut
}

// owningRecord is owning_record(tasks_dir, record_dir); recordDir "" is None.
func (r *run) owningRecord(tasksDir, recordDir string, check ownerCheck) owner {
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
	name := filepath.Base(recordDir)
	var own owner
	because := func(s string) {
		if own.why == "" {
			own.why = s
		}
	}
	unreadable := func(path, reason string) {
		because(reason)
		if own.unreadable == nil {
			own.unreadable = &unreadableRecord{path, reason}
		}
	}
	inspect := func(c string) {
		cname := pyName(c)
		if pyStem(cname) != name {
			mine, okMine := recordNumber(name, true)
			theirs, okTheirs := recordNumber(cname, false)
			if !(okMine && okTheirs && mine == theirs) {
				return
			}
		}
		st, err := r.env.Stat(corpus.StatIn{Path: c})
		if err != nil {
			if check.ci && !errors.Is(err, fs.ErrNotExist) {
				unreadable(c, osReason(err))
			}
			return
		}
		own.found = true
		if !st.IsRegular {
			unreadable(c, "it is not a regular file")
			return
		}
		data := check.data
		if filepath.FromSlash(c) != check.path {
			data, err = r.env.ReadFile(corpus.ReadFileIn{Path: c})
			if err != nil {
				if check.ci {
					unreadable(c, osReason(err))
					return
				}
				r.eprint(fmt.Sprintf("[adr-next] could not run: %s — %s", r.homeShown(c), osReason(err)))
				r.exit(1)
			}
		}
		text := universalNewlines(corpus.DecodeReplace(data.Data))
		if strings.Contains(text, "\x00") {
			unreadable(c, "it holds a NUL byte, so it is not text")
			return
		}
		if own.hasStatus {
			return
		}
		record := recordfs.RecognisedAsRecord(recordfs.RecognisedIn{Env: r.env, Path: c, Text: text, Root: r.ownerRoot(pyParent(c))})
		if !record.OK {
			because("it is not recognised as a record")
			return
		}
		if record.HasStatus {
			own.status, own.hasStatus = record.Status, true
			return
		}
		because("it has no Status line")
	}

	// The first status wins. CI must still check both conventional inputs.
	peer := withSuffix(recordDir, ".md")
	inspect(peer)
	if check.ci || !own.hasStatus {
		inspect(pyJoin(recordDir, name+".md"))
	}
	if own.hasStatus {
		return own
	}

	// Only the fallback needs a sibling listing. Preserve its 200-name limit.
	up := filepath.Dir(recordDir)
	list, err := r.env.ListDir(corpus.ListDirIn{Path: up})
	if err != nil {
		if check.ci {
			unreadable(up, osReason(err))
		}
		return own
	}
	n := 0
	for _, e := range list.Entries {
		if !strings.HasSuffix(pyLower(e.Name), ".md") {
			continue
		}
		n++
		c := pyJoin(up, e.Name)
		if !check.ci || filepath.FromSlash(c) != filepath.FromSlash(peer) {
			inspect(c)
		}
		if own.hasStatus || n == 200 {
			break
		}
	}
	return own
}

// corpusRecord is one record directory corpus_records found holding tasks.
type corpusRecord struct {
	dir, tasksDir string
	set           *taskSet
}

// unreadableRecord is one (name, why) corpus_records could not read.
type unreadableRecord struct{ name, why string }

// A single-task query narrows the walk before it opens any record. It uses
// the same loader and dependency checks, without indexing the whole corpus.
func (r *run) corpusRecords(target string, pick *int) ([]corpusRecord, []unreadableRecord) {
	info, err := r.env.Stat(corpus.StatIn{Path: target})
	if err != nil {
		return nil, []unreadableRecord{{pyName(target), osReason(err)}}
	}
	if !info.IsDir {
		return nil, nil
	}
	list, err := r.env.ListDir(corpus.ListDirIn{Path: target})
	if err != nil {
		return nil, []unreadableRecord{{pyName(target), osReason(err)}}
	}
	if pick == nil && r.scan == nil {
		r.scan = newQueryScan(r.env)
	}
	var found []corpusRecord
	var sets []*taskSet
	var unreadable []unreadableRecord
	for _, e := range list.Entries {
		if strings.HasPrefix(e.Name, ".") {
			continue
		}
		if pick != nil {
			if n, ok := recordNumber(e.Name, false); !ok || n != *pick {
				continue
			}
		}
		child := pyJoin(target, e.Name)
		st, err := r.env.Stat(corpus.StatIn{Path: child})
		if err != nil {
			if e.IsDir || !errors.Is(err, fs.ErrNotExist) {
				unreadable = append(unreadable, unreadableRecord{e.Name, osReason(err)})
			}
			continue
		}
		if !st.IsDir {
			continue
		}
		files, err := r.env.ListDir(corpus.ListDirIn{Path: child})
		if err != nil {
			unreadable = append(unreadable, unreadableRecord{e.Name, osReason(err)})
			continue
		}
		tasksDir := child
		nested := pyJoin(child, "tasks")
		st, err = r.env.Stat(corpus.StatIn{Path: nested})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			unreadable = append(unreadable, unreadableRecord{e.Name, osReason(err)})
			continue
		}
		if st.IsDir {
			tasksDir = nested
			files, err = r.env.ListDir(corpus.ListDirIn{Path: tasksDir})
			if err != nil {
				unreadable = append(unreadable, unreadableRecord{e.Name, osReason(err)})
				continue
			}
		}
		if set := r.loadEntries(tasksDir, files.Entries); set.len() > 0 {
			found = append(found, corpusRecord{child, tasksDir, set})
			sets = append(sets, set)
		}
	}
	r.settle(sets, pick == nil)
	return found, unreadable
}
