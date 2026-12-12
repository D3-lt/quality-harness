package propose

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const maxFileBytes = 512 * 1024

func filesBelow(root string) []string {
	var files []string
	stack := []string{""}
	for len(stack) != 0 && len(files) < 5000 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			rel := filepath.Join(dir, entry.Name())
			if entry.IsDir() {
				switch entry.Name() {
				case ".git", "node_modules", "dist", "build", "target", "vendor", ".venv", "venv", "__pycache__", "coverage", ".next", ".cache":
					continue
				}
				stack = append(stack, rel)
			} else if entry.Type().IsRegular() {
				files = append(files, filepath.ToSlash(rel))
			}
		}
	}
	return files
}

func readIfSmall(root, file string) string {
	f, err := os.Open(filepath.Join(root, file))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return ""
	}
	return string(data)
}

// Check the runner's required fields without accepting JSON null as an
// empty Go string or slice. A partial catalogue cannot prove absence.
func validEntry(e map[string]any) bool {
	for _, field := range []string{"label", "file", "from", "to"} {
		if _, ok := e[field].(string); !ok {
			return false
		}
	}
	tests, ok := e["tests"].([]any)
	if !ok {
		return false
	}
	for _, test := range tests {
		if _, ok := test.(string); !ok {
			return false
		}
	}
	if only, present := e["only"]; present {
		if _, ok := only.(string); !ok {
			return false
		}
	}
	return true
}

func catalogue(text string, strict bool) (string, bool) {
	var obj map[string]any
	if json.Unmarshal([]byte(text), &obj) != nil || obj == nil {
		return "", false
	}
	// A standalone mutations.json can have an adopter's own schema. Once
	// per-source catalogues appear, only entry.from records a mutation.
	if !strict {
		return text, true
	}
	entries, ok := obj["mutations"].([]any)
	if !ok {
		return "", false
	}
	var from []string
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		if !validEntry(entry) {
			return "", false
		}
		from = append(from, entry["from"].(string))
	}
	return strings.Join(from, "\n\x00"), true
}

var testFile = regexp.MustCompile(`\.(test|spec)\.[a-z]+$`)

type sources struct {
	docs, scripts, tests, catalogues []string
	strict                           bool
}

func classify(root, testsDir string) sources {
	testsDir = strings.TrimRight(strings.ReplaceAll(testsDir, "\\", "/"), "/")
	var src sources
	for _, file := range filesBelow(root) {
		isTest := strings.HasPrefix(file, testsDir+"/") || testFile.MatchString(file) || strings.HasSuffix(file, "_test.go")
		switch filepath.Ext(file) {
		case ".mjs", ".js", ".sh", ".py":
			src.scripts = append(src.scripts, file)
		case ".go":
			if !isTest {
				src.scripts = append(src.scripts, file)
			}
		}
		if isTest {
			perSource := strings.HasPrefix(file, testsDir+"/mutations/") && strings.HasSuffix(file, ".json")
			if perSource || strings.HasSuffix(file, "mutation.json") || strings.HasSuffix(file, "mutations.json") {
				src.catalogues = append(src.catalogues, file)
				src.strict = src.strict || perSource
			} else {
				src.tests = append(src.tests, file)
			}
		} else if strings.HasSuffix(file, ".md") {
			src.docs = append(src.docs, file)
		}
	}
	return src
}

// Read each test and catalogue once. A verified assertion outranks the
// catalogue, even when some other catalogue could not be inspected.
func (s sources) coverage(root string, found []candidate) []string {
	var unread []string
	for _, file := range s.tests {
		text := readIfSmall(root, file)
		for i, c := range found {
			if c.coverage != "asserted" && strings.Contains(text, c.From) {
				found[i].coverage = "asserted"
			}
		}
	}
	for _, file := range s.catalogues {
		text, ok := catalogue(readIfSmall(root, file), s.strict)
		if !ok {
			unread = append(unread, file)
			continue
		}
		for i, c := range found {
			if c.coverage == "" && strings.Contains(text, c.From) {
				found[i].coverage = "catalogued"
			}
		}
	}
	for i, c := range found {
		if c.coverage != "" {
			continue
		}
		found[i].coverage = "unasserted"
		if len(unread) > 0 {
			found[i].coverage = "unproven"
		}
	}
	return unread
}
