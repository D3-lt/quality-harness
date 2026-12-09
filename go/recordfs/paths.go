package recordfs

import (
	"strings"

	"adrlint/corpus"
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

func exists(env corpus.Env, p string) bool {
	_, err := env.Stat(corpus.StatIn{Path: p})
	return err == nil
}
