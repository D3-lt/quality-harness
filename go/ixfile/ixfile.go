// Package ixfile is the adr index file's own grammar, shared by its two writers: adr-lint, which keeps verdicts
// there (docs/port/adr-index.md), and adr, which keeps the structure of the corpus there (docs/port/adr-crud.md).
// The file is N-Quads text, one statement per line; the first line names the format and the last holds the
// sha256 of every byte before it, so a file changed in place, cut, or written by another format is no index.
//
// Each writer owns its subjects and carries the other's lines through unchanged: adr-lint owns <n:>, <g:> and
// <r:>; adr owns <a:> (a record, a task, a file) and <w:> (a worktree). Both write under the same lock file.
package ixfile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Format is the first statement's object.
const Format = "adr-index/1"

// ErrCorrupt is any file that is not a whole index.
var ErrCorrupt = errors.New("adr index: corrupt")

// Sum256 is the hex sha256 of s.
func Sum256(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// Structural says whether a statement's subject is adr's (the corpus structure) rather than adr-lint's.
func Structural(subject string) bool {
	return strings.HasPrefix(subject, "<a:") || strings.HasPrefix(subject, "<w:")
}

// FormatLine is the first line of every index.
func FormatLine() string { return fmt.Sprintf("<qh:index> <qh:format> %s .\n", Lit(Format)) }

// Seal ends body (every line, each ending in a newline) with the checksum line.
func Seal(body string) []byte {
	return []byte(body + fmt.Sprintf("<qh:index> <qh:sha256> %s .\n", Lit(Sum256(body))))
}

// Open checks the checksum line and the format line and answers the body, checksum line removed.
func Open(data []byte) (string, error) {
	body, err := OpenBytes(data)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// OpenBytes is Open over the bytes as they are: the body it answers is a slice of data, so a reader of a mapped
// file pays for no copy of it. Open copied the whole file into a string up to three times (the last newline, the
// checksum, the body), which for a large index was most of a run's memory before a line was read.
func OpenBytes(data []byte) ([]byte, error) {
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, ErrCorrupt
	}
	cut := bytes.LastIndexByte(data[:len(data)-1], '\n') + 1
	sum := sha256.Sum256(data[:cut])
	if _, p, o, _, err := ParseQuad(string(data[cut : len(data)-1])); err != nil || p != "<qh:sha256>" || o != hex.EncodeToString(sum[:]) {
		return nil, ErrCorrupt
	}
	body := data[:cut]
	first, _, _ := bytes.Cut(body, []byte("\n"))
	if s, p, o, _, err := ParseQuad(string(first)); err != nil || s != "<qh:index>" || p != "<qh:format>" || o != Format {
		return nil, fmt.Errorf("adr index: format %q, want %q", o, Format)
	}
	return body, nil
}

// ParseQuad reads `S P O [G] .` where S, P, G are <iri> and O is <iri> or a "literal"; a literal comes back unescaped.
func ParseQuad(line string) (s, p, o, g string, err error) {
	rest := line
	iri := func() (string, bool) {
		if !strings.HasPrefix(rest, "<") {
			return "", false
		}
		i := strings.IndexByte(rest, '>')
		if i < 0 {
			return "", false
		}
		v := rest[:i+1]
		rest = strings.TrimPrefix(rest[i+1:], " ")
		return v, true
	}
	var ok bool
	if s, ok = iri(); !ok {
		return "", "", "", "", ErrCorrupt
	}
	if p, ok = iri(); !ok {
		return "", "", "", "", ErrCorrupt
	}
	if strings.HasPrefix(rest, "\"") {
		v, n, e := Unlit(rest)
		if e != nil {
			return "", "", "", "", e
		}
		o = v
		rest = strings.TrimPrefix(rest[n:], " ")
	} else if o, ok = iri(); !ok {
		return "", "", "", "", ErrCorrupt
	}
	if strings.HasPrefix(rest, "<") {
		if g, ok = iri(); !ok {
			return "", "", "", "", ErrCorrupt
		}
	}
	if rest != "." {
		return "", "", "", "", ErrCorrupt
	}
	return s, p, o, g, nil
}

// Lit is an N-Quads string literal.
func Lit(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '"':
			b.WriteString(`\"`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Unlit reads one literal at the start of s: its value and how many bytes it took.
func Unlit(s string) (string, int, error) {
	var b strings.Builder
	for i := 1; i < len(s); {
		c := s[i]
		switch c {
		case '"':
			return b.String(), i + 1, nil
		case '\\':
			if i+1 >= len(s) {
				return "", 0, ErrCorrupt
			}
			switch s[i+1] {
			case '\\':
				b.WriteByte('\\')
			case '"':
				b.WriteByte('"')
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 'u':
				if i+6 > len(s) {
					return "", 0, ErrCorrupt
				}
				n, err := strconv.ParseUint(s[i+2:i+6], 16, 32)
				if err != nil {
					return "", 0, ErrCorrupt
				}
				b.WriteRune(rune(n))
				i += 6
				continue
			default:
				return "", 0, ErrCorrupt
			}
			i += 2
		default:
			b.WriteByte(c)
			i++
		}
	}
	return "", 0, ErrCorrupt
}
