package checksio

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"adrlint/textx"
)

var (
	// DATE_SHAPED_RE, TASK_SHAPED_RE and _RECORD_NUMBER (record.py 736-746): DECIMAL_DIGIT is Python's `\d`.
	nameDateShaped = regexp.MustCompile(`^[` + textx.DigitClass + `]{4}[-_.][` + textx.DigitClass + `]{1,2}[-_.]`)
	nameTaskShaped = regexp.MustCompile(`(?i)^(?:adr[-_]?)?[` + textx.DigitClass + `]{1,4}[-._]T[` + textx.DigitClass + `]+(?:[-._]|$)`)
	nameRecordNum  = regexp.MustCompile(`(?i)^(?:adr[-_]?)?([0-9]{1,4})[-._]`)
	// RECORD_FILE_RE (record.py 737): the number read with Python's `\d`.
	nameRecordFile = regexp.MustCompile(`(?i)^(?:adr[-_]?)?([` + textx.DigitClass + `]{1,4})[-._]`)
)

// RecordFileNumberIn is a record file's name.
type RecordFileNumberIn struct{ Name string }

// RecordFileNumberOut: Kind "number" with Number set, "ambiguous" (Python's None: task- or date-shaped) or "" (False:
// the name gives no number).
type RecordFileNumberOut struct {
	Number int
	Kind   string
}

// RecordFileNumber is record_file_number(name) (record.py 930).
func RecordFileNumber(in RecordFileNumberIn) RecordFileNumberOut {
	m := nameRecordFile.FindStringSubmatch(in.Name)
	if m == nil {
		return RecordFileNumberOut{}
	}
	stem := textx.Slice(in.Name, 0, textx.Len(in.Name)-len(".md"))
	if nameTaskShaped.MatchString(stem) || nameDateShaped.MatchString(in.Name) {
		return RecordFileNumberOut{Kind: "ambiguous"}
	}
	return RecordFileNumberOut{Number: int(textx.Int(textx.IntIn{Digits: m[1]}).Value.Int64()), Kind: "number"}
}

// RecordID is record_id(name) with no title (ADR-063): the id a file or directory name gives (`ADR-012`, or a dated
// stem), ok=false when the name gives none.
func RecordID(name string) (string, bool) {
	stem, shaped := name, name+"."
	if strings.HasSuffix(strings.ToLower(name), ".md") {
		stem, shaped = name[:len(name)-3], name
	}
	if nameDateShaped.MatchString(shaped) {
		return stem, true
	}
	if nameTaskShaped.MatchString(stem) {
		return "", false
	}
	if m := nameRecordNum.FindStringSubmatch(shaped); m != nil {
		n, _ := strconv.Atoi(m[1])
		return fmt.Sprintf("ADR-%03d", n), true
	}
	return "", false
}

// RecordIDNumber is the number of an `ADR-NNN` identity, ok=false for a dated stem or no identity.
func RecordIDNumber(name string) (int, bool) {
	id, ok := RecordID(name)
	if !ok || !strings.HasPrefix(id, "ADR-") {
		return 0, false
	}
	n, err := strconv.Atoi(id[len("ADR-"):])
	return n, err == nil
}
