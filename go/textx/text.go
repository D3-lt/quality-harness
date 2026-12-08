package textx

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// invisible is record._INVISIBLE (record.py 507).
func invisible(r rune) bool {
	switch {
	case r <= 0x1F, r >= 0x7F && r <= 0x9F:
		return true
	case r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x2069:
		return true
	}
	return r == 0xFEFF
}

// VisibleIn: Text, and Keep, the runes left as they are.
type VisibleIn struct{ Text, Keep string }

// VisibleOut holds the escaped text.
type VisibleOut struct{ Text string }

// Visible is record.visible: invisible runes not in Keep become `\u{hex}`.
func Visible(in VisibleIn) VisibleOut {
	var b strings.Builder
	for i := 0; i < len(in.Text); {
		r, n := utf8.DecodeRuneInString(in.Text[i:])
		if invisible(r) && !strings.ContainsRune(in.Keep, r) {
			b.WriteString(`\u{` + strconv.FormatInt(int64(r), 16) + `}`)
		} else {
			b.WriteString(in.Text[i : i+n])
		}
		i += n
	}
	return VisibleOut{Text: b.String()}
}

// ClippedIn: Text and Width in code points (>= 0).
type ClippedIn struct {
	Text  string
	Width int
}

// ClippedOut holds the possibly cut text.
type ClippedOut struct{ Text string }

// Clipped is record.clipped: whole when short enough, else cut, right-trimmed, plus "…".
func Clipped(in ClippedIn) ClippedOut {
	if Len(in.Text) <= in.Width {
		return ClippedOut{Text: in.Text}
	}
	cut := Slice(in.Text, 0, in.Width)
	return ClippedOut{Text: Strip(StripIn{Text: cut, Side: Right}).Text + "…"}
}

// Len is len(s) in code points.
func Len(s string) int { return utf8.RuneCountInString(s) }

// ByteOffset converts a code-point offset to a byte offset, clamped to [0, len(s)].
func ByteOffset(s string, cp int) int {
	b := 0
	for ; cp > 0 && b < len(s); cp-- {
		_, n := utf8.DecodeRuneInString(s[b:])
		b += n
	}
	return b
}

// CPOffset converts a byte offset to a code-point offset, clamped to [0, len(s)].
func CPOffset(s string, b int) int {
	if b > len(s) {
		b = len(s)
	}
	if b < 0 {
		b = 0
	}
	return utf8.RuneCountInString(s[:b])
}

// Slice is s[from:to] in code points for from, to >= 0 (clamped; empty when to <= from).
func Slice(s string, from, to int) string {
	if to <= from {
		return ""
	}
	a := ByteOffset(s, from)
	return s[a : a+ByteOffset(s[a:], to-from)]
}
