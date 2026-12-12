package hooks

import "strings"

// CorpusEligible reports whether a path below a walked root is an ADR
// candidate. The archive gate and the hooks must count the same records.
func CorpusEligible(relative string) bool { return dcCorpusEligible(relative) }

// UnderUninterestingDirectory reports whether the listed file lies below
// a fixture or generated directory. The root itself is never excluded.
func UnderUninterestingDirectory(relative string) bool {
	parts := strings.FieldsFunc(relative, func(r rune) bool { return r == '/' || r == '\\' })
	return len(parts) > 1 && listedUnderUninterestingDirectory(parts[:len(parts)-1])
}

// RecordID applies ADR-063 to the filename and its first unfenced title.
func RecordID(name, title string) string {
	id, _ := dcRecordID(name, title, title != "")
	return id
}

// ReferencesIn returns the distinct numbered and dated ADRs mentioned in text.
func ReferencesIn(text string) []string { return dcReferencesIn(text) }

// FirstReference is the first replacement a catalog row names. A bare date
// is prose unless the author explicitly wrote it as a filename or path.
func FirstReference(text string) string {
	for _, ref := range dcReferencesWithProvenance(dcUTF16(text)) {
		if ref.explicit || !dcBareDate.MatchString(ref.id) {
			return ref.id
		}
	}
	return ""
}

// OverrideRunsNothing recognizes a spec Cmd made entirely of successful
// no-ops, including unreachable steps after exit or on the right of ||.
// Unknown shell constructs still need an actual run and named evidence.
func OverrideRunsNothing(command string) bool {
	steps, complete, closed := shellWordsClosed(command)
	if !complete || !closed || len(steps) == 0 {
		return false
	}
	previous := ""
	for _, step := range steps {
		skipped := previous == "||"
		previous = step.ended
		if skipped {
			continue
		}
		if len(step.dynamic)+len(step.assignments)+len(step.substitutions)+len(step.opens)+len(step.closes)+step.redirects != 0 || step.negated != nil {
			return false
		}
		switch strings.Join(step.argv, " ") {
		case "true", ":", "/bin/true", "/usr/bin/true":
		case "exit", "exit 0":
			return true
		default:
			return false
		}
	}
	return true
}
