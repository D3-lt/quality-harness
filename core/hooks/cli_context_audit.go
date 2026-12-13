package hooks

import (
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"adrlint/grammar/rows"
)

type contextAudit struct {
	contextSnapshot
	Checked     int              `json:"checked"`
	Missing     []contextFinding `json:"missing"`
	Enforcement []contextFinding `json:"enforcement"`
}

// Only the audit reads lists. The ordinary lint rule still reads one leading
// token per the template. Don't turn citations in the rationale into edges.
var auditToken = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`(?i)^[*\x60]*\[?(ADR|SPEC)-([0-9]{1,4})\b(?:\]\([^)]*\))?[*\x60]*`)
})

func invalidationList(value string) ([]string, bool) {
	if dcStartsWithWord(value, "none") || dcStartsWithWord(value, "nothing") {
		return nil, true
	}
	var targets []string
	first := true
	for part := range strings.SplitSeq(value, ";") {
		for i, clause := range strings.Split(part, ". ") {
			clause = strings.TrimSpace(clause)
			for {
				m := auditToken().FindStringSubmatch(clause)
				if m == nil {
					if first || dcStartsWithWord(clause, "adr") {
						return targets, false
					}
					break
				}
				rest := strings.TrimSpace(clause[len(m[0]):])
				if !first {
					// A second sentence needs an explicit clause marker. The semicolon
					// form also admits possessives as in "ADR-001's X; ADR-002's Y".
					explicit := strings.HasPrefix(rest, "—") || strings.HasPrefix(rest, ":")
					possessive := strings.HasPrefix(rest, "'s ") || strings.HasPrefix(rest, "’s ")
					if !explicit && !(i == 0 && (rest == "" || possessive)) {
						break
					}
				}
				if strings.EqualFold(m[1], "adr") {
					targets = append(targets, dcNumberID(m[2]))
				}
				first = false
				if strings.HasPrefix(rest, ",") {
					rest = strings.TrimSpace(rest[1:])
				} else if !strings.HasPrefix(rest, "and ") {
					break
				}
				clause = strings.TrimSpace(strings.TrimPrefix(rest, "and "))
				if !auditToken().MatchString(clause) {
					if dcStartsWithWord(clause, "adr") {
						return targets, false
					}
					break
				}
				first = true
			}
		}
	}
	return targets, true
}

type auditHeader struct {
	targets, notices []string
	malformed        bool
	enforcement      contextFinding
}

func auditLines(text string) []string {
	document := dcDocumentLines(text, true)
	lines := make([]string, len(document))
	for i, line := range document {
		// Four columns of indentation mark code, including a tab after
		// up to three spaces. Keep blank lines so lists and tables retain
		// their boundaries when an example is hidden.
		if !line.fenced && !strings.HasPrefix(line.text, "    ") && !strings.HasPrefix(strings.TrimLeft(line.text, " "), "\t") {
			lines[i] = line.text
		}
	}
	return lines
}

func readAuditHeader(text, status string) auditHeader {
	h := auditHeader{enforcement: contextFinding{Kind: "absent", Reason: "Enforced-by is absent"}}
	lines := auditLines(text)
	if strings.Contains(text, "<!--") {
		status, _ = dcRecordStatus(strings.Join(lines, "\n"))
	}
	notices := []string{status}
	var declarations []string
	list := false
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if dcStatusHeading.MatchString(s) {
			break
		}
		if list {
			switch {
			case strings.HasPrefix(s, "- "), strings.HasPrefix(s, "* "), strings.HasPrefix(s, "+ "):
				declarations = append(declarations, strings.TrimSpace(s[2:]))
				continue
			case s == "", len(declarations) != 0 && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")):
				// Loose lists and indented continuation lines still belong to this field.
				continue
			}
			list = false
		}
		if strings.HasPrefix(s, "# ") {
			notices = append(notices, s)
			continue
		}
		name, value, ok := strings.Cut(s, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(strings.TrimPrefix(value, "**"))
		switch asciiLower(strings.Trim(name, "*")) {
		case "invalidates":
			if declarations != nil {
				h.malformed = true
			}
			list = value == ""
			if list {
				declarations = []string{}
			} else {
				declarations = append(declarations, value)
			}
		case "current scope", "amended-by", "amended by", "invalidated-by", "invalidated by", "superseded-by", "superseded by":
			notices = append(notices, value)
		case "enforced-by":
			value = strings.Trim(value, "*\x60 ")
			switch {
			case dcStartsWithWord(value, "none"):
				why := strings.TrimSpace(strings.TrimLeft(value[4:], " \t—–-:."))
				if why == "" || strings.HasPrefix(why, "<") {
					h.enforcement = contextFinding{Kind: "none", Reason: "Enforced-by says None without a reason"}
				} else {
					h.enforcement = contextFinding{Kind: "explained", Reason: "Enforced-by: " + value}
				}
			case len(dcDeclaredEnforcement(s)) == 0:
				h.enforcement = contextFinding{Kind: "empty", Reason: "Enforced-by names no check or reason"}
			default:
				h.enforcement = contextFinding{}
			}
		}
	}
	if declarations != nil && len(declarations) == 0 {
		h.malformed = true
	}
	for _, decl := range declarations {
		targets, ok := invalidationList(decl)
		if !ok {
			h.malformed = true
			break
		}
		h.targets = append(h.targets, targets...)
	}
	if h.malformed {
		h.targets = nil
	} else {
		h.targets = dcOrdered(h.targets)
	}
	h.notices = dcReferencesIn(strings.Join(notices, "\n"))
	return h
}

type auditCatalogRow struct {
	href    string
	notices []string
}

// Only an ADR table beside the target is its catalog. An unrelated README
// or a reference in the title of a different decision is not a notice.
func auditCatalog(text string) map[string][]auditCatalogRow {
	catalog := map[string][]auditCatalogRow{}
	width, adrHeader := 0, false
	for _, table := range rows.GFMRows(rows.RowsIn{Lines: auditLines(text)}).Rows {
		if !table.Found.InTable || table.Delimiter {
			continue
		}
		cells := table.Cells
		if table.Header {
			width = len(cells)
			if width >= 2 && strings.EqualFold(cells[0], "ADR") {
				adrHeader = true
			}
			continue
		}
		cells = cells[:min(width, len(cells))]
		if len(cells) < 2 {
			continue
		}
		m := auditToken().FindStringSubmatch(cells[0])
		if m == nil || !strings.EqualFold(m[1], "adr") {
			continue
		}
		id := dcNumberID(m[2])
		row := auditCatalogRow{notices: dcReferencesIn(strings.Join(cells[1:], " "))}
		if link := dcCatalogLink.FindStringSubmatch(cells[0]); link != nil {
			href, _, _ := strings.Cut(link[1], "#")
			row.href = path.Clean(posixListed(href))
		}
		catalog[id] = append(catalog[id], row)
	}
	// A recognized, empty catalog still owes a row for every target.
	// Keep recognizing populated catalogs with other column names.
	if !adrHeader && len(catalog) == 0 {
		return nil
	}
	return catalog
}

func auditRecords(root string, c *dcCorpus, snapshot contextSnapshot) contextAudit {
	out := contextAudit{contextSnapshot: snapshot, Missing: []contextFinding{}, Enforcement: []contextFinding{}}
	byID := map[string]*dcRecord{}
	headers := map[*dcRecord]auditHeader{}
	relative := func(file string) string { return posixListed(relPath(root, file)) }
	unavailable := func(file, id string) {
		if specName(filepath.Base(file)) {
			return
		}
		if id == "" {
			id, _ = dcRecordID(filepath.Base(file), "", false)
		}
		if id != "" {
			byID[id] = nil
		}
	}
	for _, u := range c.unreadable {
		unavailable(u.file, u.id)
	}
	for _, file := range c.notRecognised {
		unavailable(file, "")
	}
	for _, record := range c.records {
		if specName(filepath.Base(record.file)) {
			continue
		}
		if _, seen := byID[record.id]; seen {
			byID[record.id] = nil
		} else {
			byID[record.id] = record
		}
		if record.standing.kind != "governing" || record.standing.frozen {
			continue
		}
		file := relative(record.file)
		text, err := c.raw.read(record.file)
		if err != nil {
			out.unknown(contextFinding{File: file, Kind: "record", Reason: dcErrorCode(err)})
			byID[record.id] = nil
			continue
		}
		header := readAuditHeader(dcNormaliseCR(text), record.standing.status)
		if header.malformed {
			out.unknown(contextFinding{File: file, Kind: "invalidates", Reason: "Invalidates has a malformed or repeated declaration"})
		}
		if item := header.enforcement; item.Kind != "" {
			item.File = file
			out.Enforcement = append(out.Enforcement, item)
		}
		headers[record] = header
	}
	listed := map[string]bool{}
	for _, p := range c.tracked.files {
		if path.Base(p) == "README.md" {
			listed[p] = true
		}
	}
	catalogs := map[string]map[string][]auditCatalogRow{}
	for _, source := range c.records {
		targets := headers[source].targets
		if len(targets) == 0 {
			continue
		}
		file := relative(source.file)
		if !source.hasNumber || byID[source.id] != source {
			out.unknown(contextFinding{File: file, Kind: "invalidates", Reason: "Invalidates needs a unique source ADR number"})
			continue
		}
		for _, id := range targets {
			target, exists := byID[id]
			item := contextFinding{File: file, Kind: "target", Source: source.id, Target: id}
			switch {
			case target == nil && (exists || snapshot.Look != "ok"):
				item.Reason = "Invalidates target is ambiguous, unreadable or has uncertain standing"
				out.unknown(item)
				continue
			case target == nil:
				out.Checked++
				item.Reason = "Invalidates target was not found"
				out.Missing = append(out.Missing, item)
				continue
			case target == source:
				item.Reason = "Invalidates names its own record"
				out.unknown(item)
				continue
			case target.standing.kind != "governing" || target.standing.frozen:
				continue
			}
			out.Checked++
			if !slices.Contains(headers[target].notices, source.id) {
				item.File = relative(target.file)
				item.Kind = "notice"
				item.Reason = "Name the amending ADR in the title, Status or Current scope"
				out.Missing = append(out.Missing, item)
			}
			catalog := path.Join(path.Dir(relative(target.file)), "README.md")
			if !listed[catalog] {
				continue
			}
			rows, read := catalogs[catalog]
			if !read {
				text, err := c.raw.read(filepath.Join(root, filepath.FromSlash(catalog)))
				if err != nil || strings.ContainsRune(text, 0) {
					out.unknown(contextFinding{File: catalog, Kind: "catalog", Reason: "could not read catalog text"})
				} else {
					rows = auditCatalog(dcNormaliseCR(text))
				}
				catalogs[catalog] = rows
			}
			if rows == nil {
				continue
			}
			item.File = catalog
			item.Kind = "catalog"
			entries := rows[id]
			switch {
			case len(entries) > 1 || len(entries) == 1 && entries[0].href != "" && entries[0].href != filepath.Base(target.file):
				item.Reason = "Catalog row is ambiguous or links to a different file"
				out.unknown(item)
			case len(entries) == 0 || !slices.Contains(entries[0].notices, source.id):
				item.Reason = "Name the amending ADR in the target's catalog row"
				out.Missing = append(out.Missing, item)
			}
		}
	}
	return out
}
