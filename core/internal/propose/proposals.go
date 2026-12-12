package propose

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Only the runner's catalogue schema is exported to JSON. "only" is an
// empty string until a campaign records the test that killed the mutant.
type candidate struct {
	Label          string   `json:"label"`
	File           string   `json:"file"`
	From           string   `json:"from"`
	To             string   `json:"to"`
	Tests          []string `json:"tests"`
	Only           string   `json:"only"`
	kind, coverage string
}

var (
	frontmatter  = regexp.MustCompile(`(?s)^---\r?\n(.*?)\r?\n---(?:\r?\n|$)`)
	sentenceEnd  = regexp.MustCompile(`([a-z)\x60])\.\s+`)
	separator    = regexp.MustCompile(`[,;]|\s+—\s+`)
	conjunction  = regexp.MustCompile(`(?i)^(or|and|then)\s+`)
	word         = regexp.MustCompile(`[a-zA-Z]{3}`)
	flagPattern  = regexp.MustCompile(`--[a-z][a-z0-9]*(?:-[a-z0-9]+)*`)
	scriptSuffix = regexp.MustCompile(`\.(mjs|js|sh|py|ts)$`)
)

// Keep this scalar reader aligned with the metadata suite's folded-line
// shape. A different normalization would propose text absent from source.
func description(text string) string {
	match := frontmatter.FindStringSubmatch(text)
	if match == nil {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(match[1], "\r\n", "\n"), "\n")
	for i, line := range lines {
		value, ok := strings.CutPrefix(line, "description:")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch value {
		case "", ">", ">-", "|", "|-":
			var continued []string
			for _, next := range lines[i+1:] {
				if next != "" && next[0] != ' ' && next[0] != '\t' {
					break
				}
				if trimmed := strings.TrimSpace(next); trimmed != "" {
					continued = append(continued, trimmed)
				}
			}
			return strings.Join(continued, " ")
		default:
			if value[0] == '\'' || value[0] == '"' {
				value = value[1:]
			}
			if strings.HasSuffix(value, "'") || strings.HasSuffix(value, "\"") {
				value = value[:len(value)-1]
			}
			return value
		}
	}
	return ""
}

func descriptionClauses(value string) []string {
	var clauses []string
	for _, part := range separator.Split(sentenceEnd.ReplaceAllString(value, "$1,"), -1) {
		clause := strings.TrimRight(conjunction.ReplaceAllString(strings.TrimSpace(part), ""), ".;,")
		length := len(utf16.Encode([]rune(clause)))
		if length >= 14 && length <= 140 && word.MatchString(clause) && !strings.ContainsRune("\x60/.", rune(clause[0])) {
			clauses = append(clauses, clause)
		}
	}
	return clauses
}

func tokenByte(b byte) bool {
	return b == '-' || b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func namedOnce(text, tool string) bool {
	if tool == "" {
		return false
	}
	found := false
	for offset := 0; offset < len(text); {
		i := strings.Index(text[offset:], tool)
		if i < 0 {
			break
		}
		i += offset
		end := i + len(tool)
		if (i == 0 || !tokenByte(text[i-1])) && (end == len(text) || !tokenByte(text[end])) {
			if found {
				return false
			}
			found = true
			offset = end
		} else {
			offset = i + 1
		}
	}
	return found
}

func shipped(root string) []string {
	var names []string
	for _, dir := range []string{"bin", "scripts"} {
		entries, _ := os.ReadDir(filepath.Join(root, dir))
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".cmd") {
				names = append(names, scriptSuffix.ReplaceAllString(entry.Name(), ""))
			}
		}
	}
	return names
}

func proposals(root, testsDir string) ([]candidate, []string) {
	src := classify(root, testsDir)
	tools := shipped(root)
	var found []candidate
	flags := map[string]bool{}
	for _, file := range src.docs {
		text := readIfSmall(root, file)
		if text == "" {
			continue
		}
		seen := map[string]bool{}
		add := func(kind, from, to string) {
			if seen[from] {
				return
			}
			seen[from] = true
			shown := from
			if units := utf16.Encode([]rune(from)); len(units) > 48 {
				shown = string(utf16.Decode(units[:45])) + "..."
			}
			found = append(found, candidate{
				Label: kind + ": " + file + " — " + shown, File: file, From: from, To: to, Tests: []string{}, kind: kind,
			})
		}
		if strings.HasSuffix(file, "SKILL.md") {
			for _, clause := range descriptionClauses(description(text)) {
				if strings.Count(text, clause) == 1 {
					add("routing-clause", clause, "")
				}
			}
		}
		for _, tool := range tools {
			if namedOnce(text, tool) {
				add("named-tool", tool, tool+"-absent")
			}
		}
		for _, loc := range flagPattern.FindAllStringIndex(text, -1) {
			if loc[0] > 0 && tokenByte(text[loc[0]-1]) {
				continue
			}
			flag := text[loc[0]:loc[1]]
			if strings.Count(text, flag) == 1 {
				flags[flag] = false
				add("documented-flag", flag, flag+"-absent")
			}
		}
	}
	// Flags for other programs are not this tree's contracts. Compare
	// against one implementation file at a time instead of rereading the
	// whole tree for each document.
	remaining := len(flags)
	for _, file := range src.scripts {
		if remaining == 0 {
			break
		}
		text := readIfSmall(root, file)
		for flag, declared := range flags {
			if !declared && strings.Contains(text, flag) {
				flags[flag] = true
				remaining--
			}
		}
	}
	found = slices.DeleteFunc(found, func(c candidate) bool { return c.kind == "documented-flag" && !flags[c.From] })
	unread := src.coverage(root, found)
	order := collate.New(language.English)
	slices.SortStableFunc(found, func(a, b candidate) int {
		if cmp := order.CompareString(a.File, b.File); cmp != 0 {
			return cmp
		}
		return order.CompareString(a.From, b.From)
	})
	return found, unread
}
