package main

import (
	"regexp"
	"strings"

	"adrlint/corpus"
	"adrlint/textx"
)

// pyPath is str(Path(s)): empty and "." components dropped, "." for nothing.
func pyPath(s string) string {
	lead := ""
	if strings.HasPrefix(s, "/") {
		lead = "/"
	}
	var parts []string
	for _, p := range strings.Split(s, "/") {
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		if lead != "" {
			return "/"
		}
		return "."
	}
	return lead + strings.Join(parts, "/")
}

func pyName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	if p == "." {
		return ""
	}
	return p
}

func pyParent(p string) string {
	i := strings.LastIndex(p, "/")
	switch {
	case i < 0:
		return "."
	case i == 0:
		return "/"
	}
	return p[:i]
}

func pyJoin(a, b string) string {
	if a == "." || a == "" {
		return b
	}
	if strings.HasSuffix(a, "/") {
		return a + b
	}
	return a + "/" + b
}

// pySuffix is Path.suffix.
func pySuffix(name string) string {
	i := strings.LastIndex(name, ".")
	if i <= 0 || i == len(name)-1 {
		return ""
	}
	return name[i:]
}

func pyStem(name string) string { return strings.TrimSuffix(name, pySuffix(name)) }

// withSuffix is Path.with_suffix.
func withSuffix(p, suffix string) string {
	return pyJoin(pyParent(p), pyStem(pyName(p))+suffix)
}

func isMD(name string) bool { return strings.HasSuffix(name, ".md") }

// globMD is Path.glob("*.md"): names (files and directories) in code point order.
func globMD(env corpus.Env, dir string) []string {
	ls, err := env.ListDir(corpus.ListDirIn{Path: dir})
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ls.Entries {
		if isMD(e.Name) {
			out = append(out, e.Name)
		}
	}
	return out
}

func isDir(env corpus.Env, p string) bool {
	st, err := env.Stat(corpus.StatIn{Path: p})
	return err == nil && st.IsDir
}

func exists(env corpus.Env, p string) bool {
	_, err := env.Stat(corpus.StatIn{Path: p})
	return err == nil
}

func oneLine(s string) string { return textx.Visible(textx.VisibleIn{Text: s}).Text }

var stemTaskID = regexp.MustCompile(`(?i)T[0-9]+`)

// searchStemTaskID is _STEM_TASK_ID.search: `(?<![A-Za-z0-9])T\d+(?![A-Za-z0-9])`, re.I. Go has no
// lookaround, so each candidate's neighbours are checked here (an ASCII class, as the Python pattern writes it).
func searchStemTaskID(s string) (string, bool) {
	alnum := func(b byte) bool {
		return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
	}
	for _, loc := range stemTaskID.FindAllStringIndex(s, -1) {
		// the leftmost-longest run at loc[0]; a shorter digit run is never right (the next char would be a digit)
		if loc[0] > 0 && alnum(s[loc[0]-1]) {
			continue
		}
		if loc[1] < len(s) && alnum(s[loc[1]]) {
			continue
		}
		return s[loc[0]:loc[1]], true
	}
	return "", false
}

var (
	titleTaskID = regexp.MustCompile(`^#\s+(?:Task\s+)?\S*?(T[0-9]+)\b`)
	stemID      = regexp.MustCompile(`(?i)^(T[0-9]+)`)
)

// stemTaskIDOf is stem_task_id: `(T\d+)(?!\d)` at the start of the stem, upper-cased.
func stemTaskIDOf(stem string) string {
	m := stemID.FindStringSubmatch(stem)
	if m == nil {
		return ""
	}
	return strings.ToUpper(m[1])
}

// taskID is task_id(path, text).
func taskID(stem, text string) string {
	if m := titleTaskID.FindStringSubmatch(text); m != nil {
		return strings.ToUpper(m[1])
	}
	return stemTaskIDOf(stem)
}

// taskKey is task_key.
func taskKey(stem, text string) string {
	if id, ok := searchStemTaskID(stem); ok {
		return strings.ToUpper(id)
	}
	return taskID(stem, text)
}
