package lint

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"adrlint/corpus"
	"adrlint/grammar/rows"
	"adrlint/textx"
)

// refuseIrregular is refuse_irregular (adr-lint 1138): could-not-run, exit 2, for a named path that exists and is
// not a regular file. It asks Stat, which never opens, so a FIFO is never waited on. A missing path is left to the read.
func (sh *shared) refuseIrregular(sink *sinkEnv, p string) {
	if st, err := sink.Stat(corpus.StatIn{Path: p}); err == nil && !st.IsRegular {
		sink.eprint(fmt.Sprintf("[adr-lint] could not run: %s \u2014 not a regular file", oneLine(homeShown(sink, p))))
		exit(2)
	}
}

// refuseSpecial is refuse_special (adr-lint 1153): refuseIrregular for a read whose site answers a directory its own way.
func (sh *shared) refuseSpecial(sink *sinkEnv, p string) {
	if !isDir(sink, p) {
		sh.refuseIrregular(sink, p)
	}
}

// readRegular is the one reader of a task or index file: refuse a path that is not a regular file (a directory too,
// unless special), then read it; a read that fails is could-not-run, shown as the main handler shows it (adr-lint 7481).
func (sh *shared) readRegular(sink *sinkEnv, p string, special bool) []byte {
	if special {
		sh.refuseSpecial(sink, p)
	} else {
		sh.refuseIrregular(sink, p)
	}
	r, err := sink.ReadFile(corpus.ReadFileIn{Path: p})
	if err != nil {
		sh.couldNotRun(sink, sh.shownByRealPath(sink, p), err)
	}
	return r.Data
}

// shownByRealPath is the failing path relative to the working directory by its real path, so no home path leaves in the reason.
func (sh *shared) shownByRealPath(sink *sinkEnv, p string) string {
	real, err1 := sink.Resolve(corpus.ResolveIn{Path: p})
	cwd, err2 := sink.Resolve(corpus.ResolveIn{Path: "."})
	if err1 != nil || err2 != nil {
		return p
	}
	if rel, err := filepath.Rel(cwd.Path, real.Path); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return p
}

var (
	specFactID = regexp.MustCompile(`^F-[` + textx.DigitClass + `]+$`)
	specCaseID = regexp.MustCompile(`(?m)^### (UC[` + textx.DigitClass + `]+-S[` + textx.DigitClass + `]+) \[(?:happy|failure)\] .+ \[@(?:spec|implemented)\]`)
)

// specIDs is spec_ids (adr-lint 759): the fact and scenario ids the spec file tags @spec or @implemented. A spec that
// is not a regular file ends the run (refuse_special); a directory there keeps the read's own answer.
func (sh *shared) specIDs(sink *sinkEnv, p string) []string {
	text := strings.ReplaceAll(strings.ReplaceAll(corpus.DecodeReplace(sh.readRegular(sink, p, true)), "\r\n", "\n"), "\r", "\n")
	seen := map[string]bool{}
	var ids []string
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, row := range rows.GFMRows(rows.RowsIn{Lines: splitLineTexts(text)}).Rows {
		if len(row.Cells) == 0 || !specFactID.MatchString(row.Cells[0]) {
			continue
		}
		for _, c := range row.Cells[1:] {
			if c == "@spec" || c == "@implemented" {
				add(row.Cells[0])
				break
			}
		}
	}
	for _, m := range specCaseID.FindAllStringSubmatch(text, -1) {
		add(m[1])
	}
	return ids
}
