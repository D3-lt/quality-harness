package hooks

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	workFenceOpen     = regexp.MustCompile("^( {0,3}((?:[-*+]|\\d{1,9}[.)])[ \\t]+)?)(`{3,}|~{3,})(.*)$")
	workFenceClose    = regexp.MustCompile("^([ \\t]*)(`{3,}|~{3,})[ \\t]*$")
	workBlockComment  = regexp.MustCompile(`(?ms)^ {0,3}<!--.*?(?:-->|\z)`)
	workInlineComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	workBlankLine     = regexp.MustCompile(`\n[ \t]*\n`)
	workHTMLCode      = regexp.MustCompile(`(?is)<pre\b[^>]*>.*?(?:</pre\s*>|\z)|<code\b[^>]*>.*?(?:</code\s*>|\z)`)
	workHTMLTag       = regexp.MustCompile(`</?[A-Za-z][^<>]*>`)
	workStatusValue   = regexp.MustCompile(`\*\*Status:\*\*[ \t]*([^\n*]+)`)
	workKnownStatus   = regexp.MustCompile(`^(?:grilling|draft|ready-for-adr|superseded)(?:[^\w"'<>=-]|$)`)
)

func workMask(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' {
			return r
		}
		return ' '
	}, text)
}

// A code span closes on the next run of exactly the same width, never across
// a blank line. Index closing runs once to avoid rescanning long paragraphs.
func workMaskSpans(paragraph string) string {
	runs := backtickRun.FindAllStringIndex(paragraph, -1)
	if len(runs) < 2 {
		return paragraph
	}
	next := make([]int, len(runs))
	seen := map[int]int{}
	for i := len(runs) - 1; i >= 0; i-- {
		width := runs[i][1] - runs[i][0]
		next[i] = seen[width]
		seen[width] = i
	}
	var b strings.Builder
	start := 0
	for i := 0; i < len(runs); i++ {
		if next[i] == 0 {
			continue
		}
		b.WriteString(paragraph[start:runs[i][0]])
		start = runs[next[i]][1]
		b.WriteString(workMask(paragraph[runs[i][0]:start]))
		i = next[i]
	}
	b.WriteString(paragraph[start:])
	return b.String()
}

func workMaskParagraphs(text string, mask func(string) string) string {
	var b strings.Builder
	start := 0
	for _, blank := range workBlankLine.FindAllStringIndex(text, -1) {
		b.WriteString(mask(text[start:blank[0]]))
		b.WriteString(text[blank[0]:blank[1]])
		start = blank[1]
	}
	b.WriteString(mask(text[start:]))
	return b.String()
}

// A Status printed by an example isn't the status of the surrounding spec.
// Preserve line breaks while masking so two lines cannot form a declaration.
func workMaskedMarkdown(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	fence, list := "", 0
	afterBlank, indented := true, false
	for i, line := range lines {
		lead := len(line) - len(strings.TrimLeft(line, " \t"))
		blank := lead == len(line)
		if fence != "" {
			if list > 0 && !blank && lead < list {
				fence = ""
			} else {
				if close := workFenceClose.FindStringSubmatch(line); close != nil && lead <= list+3 && close[2][0] == fence[0] && len(close[2]) >= len(fence) {
					fence = ""
				}
				lines[i], afterBlank = "", false
				continue
			}
		}
		open := workFenceOpen.FindStringSubmatch(line)
		if open != nil && !(open[3][0] == '`' && strings.Contains(open[4], "`")) {
			fence, list = open[3], 0
			if open[2] != "" {
				list = len(open[1])
			}
			lines[i], afterBlank = "", false
			continue
		}
		if !blank && (strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t")) && (afterBlank || indented) {
			lines[i], indented, afterBlank = "", true, false
			continue
		}
		if !blank {
			indented = false
		}
		afterBlank = blank
	}
	text = workBlockComment.ReplaceAllStringFunc(strings.Join(lines, "\n"), workMask)
	text = workMaskParagraphs(text, func(p string) string { return workInlineComment.ReplaceAllStringFunc(p, workMask) })
	text = workMaskParagraphs(text, workMaskSpans)
	text = workHTMLCode.ReplaceAllStringFunc(text, workMask)
	return workHTMLTag.ReplaceAllStringFunc(text, workMask)
}

func workSpecStatus(text string) string {
	if text == "" || strings.ContainsRune(text, 0) {
		return ""
	}
	status := ""
	for _, match := range workStatusValue.FindAllStringSubmatch(workMaskedMarkdown(text), -1) {
		value, _, _ := strings.Cut(match[1], "·")
		value = dcJSLower(dcJSTrim(value))
		if value == "" {
			continue
		}
		if status != "" && status != value {
			return ""
		}
		status = value
	}
	if !workKnownStatus.MatchString(status) {
		return ""
	}
	return status
}

var (
	workFact       = regexp.MustCompile(`^F-\d+$`)
	workScenario   = regexp.MustCompile(`^### (UC\d+-S\d+)\b`)
	workRetired    = regexp.MustCompile(`\[@retired\][\s\p{Z}\x{feff}]*(?:→|->)`)
	workCovers     = regexp.MustCompile(`\*\*Covers:\*\*[\s\p{Z}\x{feff}]*([^\n]+)`)
	workNoCover    = regexp.MustCompile(`\bnone\b`)
	workCoveredIDs = regexp.MustCompile(`\b(?:F-\d+|UC\d+-S\d+)\b`)
	workSpecRef    = regexp.MustCompile(`(?m)^\*\*Spec:\*\*([^\n]*)`)
)

func workBoundIDs(text string) (live map[string]bool, hasRetired bool) {
	live = map[string]bool{}
	lines := strings.Split(text, "\n")
	tag := -1
	for _, row := range dcGfmTableRows(lines) {
		if len(row.cells) == 0 {
			continue
		}
		first := row.cells[0]
		if !workFact.MatchString(first) {
			if row.width < 0 {
				tag = -1
				for i, cell := range row.cells {
					if asciiLower(cell) == "tag" {
						tag = i
						break
					}
				}
			}
			continue
		}
		if row.width == len(row.cells) && tag >= 0 && tag < len(row.cells) && row.cells[tag] == "@retired" {
			hasRetired = true
		} else {
			live[first] = true
		}
	}
	for _, line := range lines {
		if match := workScenario.FindStringSubmatch(line); match != nil {
			if workRetired.MatchString(line) {
				hasRetired = true
			} else {
				live[match[1]] = true
			}
		}
	}
	return live, hasRetired
}

func workCoversIn(text string, ids map[string]bool) {
	match := workCovers.FindStringSubmatch(text)
	if match == nil || workNoCover.MatchString(asciiLower(match[1])) {
		return
	}
	for _, id := range workCoveredIDs.FindAllString(match[1], -1) {
		ids[id] = true
	}
}

// A record covers only its own spec. Keep the historical conservative rule
// for undecided records, whose claims cannot safely be assigned to one spec.
func workSpecCoverage(root string, c *dcCorpus, specs, plans []string) (uncovered, unproven []string) {
	bySpec := map[string]map[string]bool{}
	for _, spec := range specs {
		bySpec[spec] = map[string]bool{}
	}
	if len(bySpec) == 0 {
		return nil, nil
	}
	for _, record := range c.records {
		text := c.workRead(record.file)
		match := workSpecRef.FindStringSubmatch(text)
		if match == nil {
			continue
		}
		value := strings.TrimRight(strings.TrimLeft(match[1], "`<> \t"), "`<> \t\r")
		if value == "" || strings.HasPrefix(asciiLower(value), "none") {
			continue
		}
		ids := bySpec[workResolve(filepath.Dir(record.file), value)]
		if ids == nil {
			ids = bySpec[workResolve(root, value)]
		}
		if ids == nil {
			continue
		}
		workCoversIn(text, ids)
		for _, task := range record.taskFiles {
			workCoversIn(c.workRead(task), ids)
		}
	}
	everywhere := map[string]bool{}
	for _, entry := range c.unreadable {
		workCoversIn(c.workRead(entry.file), everywhere)
	}
	for _, task := range plans {
		workCoversIn(c.workRead(task), everywhere)
	}
	for _, spec := range specs {
		text := c.workRead(spec)
		status := workSpecStatus(text)
		if status == "" {
			unproven = append(unproven, spec)
			continue
		}
		if !strings.HasPrefix(status, "ready-for-adr") {
			continue
		}
		live, retired := workBoundIDs(text)
		missing := len(live) == 0 && !retired
		for id := range live {
			if !everywhere[id] && !bySpec[spec][id] {
				missing = true
				break
			}
		}
		if missing {
			uncovered = append(uncovered, spec)
		}
	}
	return uncovered, unproven
}
