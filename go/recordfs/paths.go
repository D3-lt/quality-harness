package recordfs

import (
	"path/filepath"
	"strings"

	"adrlint/corpus"
)

// pyPath is str(Path(s)): empty and "." components dropped, "." for nothing.
func pyPath(s string) string {
	s = filepath.FromSlash(s)
	volume := filepath.VolumeName(s)
	s = strings.TrimPrefix(s, volume)
	sep := string(filepath.Separator)
	lead := volume
	if strings.HasPrefix(s, sep) || (s == "" && strings.HasPrefix(volume, sep+sep)) {
		lead += sep
	}
	var parts []string
	for _, p := range strings.Split(s, sep) {
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		if lead != "" {
			return lead
		}
		return "."
	}
	return lead + strings.Join(parts, sep)
}

func pyName(p string) string {
	_, name := filepath.Split(pyPath(p))
	if name == "." {
		return ""
	}
	return name
}

func pyParent(p string) string {
	dir, _ := filepath.Split(pyPath(p))
	return pyPath(dir)
}

func pyJoin(a, b string) string {
	if a == "." || a == "" || filepath.IsAbs(b) {
		return pyPath(b)
	}
	a = pyPath(a)
	sep := string(filepath.Separator)
	if strings.HasSuffix(a, sep) || a == filepath.VolumeName(a) {
		return pyPath(a + b)
	}
	return pyPath(a + sep + b)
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
