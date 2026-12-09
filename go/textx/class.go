package textx

import (
	"fmt"
	"sort"
	"strings"
)

// IsSpace reports whether Python's str.isspace (and re `\s`) is true for r.
func IsSpace(r rune) bool {
	switch {
	case r >= 0x09 && r <= 0x0D, r >= 0x1C && r <= 0x20:
		return true
	case r == 0x85, r == 0xA0, r == 0x1680, r >= 0x2000 && r <= 0x200A:
		return true
	case r == 0x2028, r == 0x2029, r == 0x202F, r == 0x205F, r == 0x3000:
		return true
	}
	return false
}

// IsDigit reports whether re `\d` matches r in a str pattern (Python's table, tables_gen.go).
func IsDigit(r rune) bool { return inTable(digitTable, r) }

// IsWord reports whether re `\w` matches r in a str pattern (Python's table, tables_gen.go).
func IsWord(r rune) bool { return inTable(wordTable, r) }

func inTable(t [][2]rune, r rune) bool {
	i := sort.Search(len(t), func(i int) bool { return t[i][1] >= r })
	return i < len(t) && t[i][0] <= r
}

// DigitClass is Python's `\d` for str patterns as an RE2 class body (the runs of digitTable).
var DigitClass = classBody(digitTable)

// WordClass is Python's `\w` for str patterns as an RE2 class body (the runs of wordTable).
var WordClass = classBody(wordTable)

func classBody(t [][2]rune) string {
	var b strings.Builder
	for _, r := range t {
		fmt.Fprintf(&b, `\x{%x}`, r[0])
		if r[1] != r[0] {
			fmt.Fprintf(&b, `-\x{%x}`, r[1])
		}
	}
	return b.String()
}
