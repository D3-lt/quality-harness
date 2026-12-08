// Package textx is the pure text layer of the adr-lint port: the places where Python's
// str and re behave differently from Go's strings and regexp. Everything here is a T
// (no I/O). Offsets are code points (Python str indices), never bytes; ByteOffset and
// CPOffset convert at the boundary. A string is read as UTF-8; an invalid byte counts as
// one U+FFFD rune (Python text never holds one).
//
// Contracts, each with the Python it mirrors (plugin/lib/record.py, plugin/bin/adr-lint):
//
//   - Strip: str.strip / lstrip / rstrip. Default form removes Python's whitespace (the
//     set str.isspace is true for: \t\n\v\f\r, \x1c-\x1f, space, \x85, \xa0, U+1680,
//     U+2000-200A, U+2028, U+2029, U+202F, U+205F, U+3000). The explicit form
//     (Explicit true) removes exactly the runes of Cutset; an empty Cutset removes
//     nothing. Used at record.py 858, 1210 (cutset EdgeSpace = record._EDGE_SPACE, 804),
//     adr-lint 825 (" \t.,;:") and the many bare .strip() calls.
//   - Splitlines: str.splitlines(): breaks are \n \r \r\n \v \f \x1c \x1d \x1e \x85
//     U+2028 U+2029; no trailing empty line. adr-lint 373, 951, 7134.
//   - SplitLines: record.split_lines (record.py 379): only \r\n, \r, \n end a line;
//     returns each line with the code-point offset of its first character and of the
//     character just past its break (len for an unterminated last line).
//   - IsSpace, IsDigit, IsWord: what \s, \d, \w match for a str pattern in Python's re
//     (Unicode): \s = isspace, \d = decimal digits (category Nd), \w = alphanumeric or
//     underscore. Unicode data is that of the Python the fixtures came from
//     (testdata/classes.json "unicode").
//   - Visible: record.visible (record.py 512): each C0/C1 control, DEL, U+200B-200F,
//     U+202A-202E, U+2060-2069 and U+FEFF not named in Keep becomes `\u{hex}` (lowercase
//     hex). Keep is a set of runes; "" keeps nothing (adr-lint one_line, 142);
//     record.py's own default is "\t".
//   - Clipped: record.clipped (record.py 1294): Text whole when it has at most Width
//     code points, else its first Width code points, trailing whitespace removed, plus
//     "…". Width must be >= 0.
//   - Len, Slice, ByteOffset, CPOffset: len(s), s[a:b] for 0 <= a, b (clamped as Python
//     does), and the two offset conversions (clamped to the string).
//
// Fixtures: testdata/gen.py writes testdata/*.json with Python's own answers; the tests
// compare every code point 0..0x10FFFF and generated strings against them.
package textx
