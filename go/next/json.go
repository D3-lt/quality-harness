package next

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// The JSON adr-next prints is Python's json.dumps: ensure_ascii, separators ", " and ": ", and with indent=2 each item
// on its own line. A value is nil (null), bool, int, string, []any (array) or object (keys in the dict's own order).

type member struct {
	key   string
	value any
}

type object []member

// dumps is json.dumps(v, indent=2) when pretty, else json.dumps(v).
func dumps(v any, pretty bool) string {
	var b strings.Builder
	writeJSON(&b, v, pretty, 0)
	return b.String()
}

func writeJSON(b *strings.Builder, v any, pretty bool, level int) {
	open := func(c byte, n int) {
		b.WriteByte(c)
		if pretty && n > 0 {
			b.WriteString("\n" + strings.Repeat("  ", level+1))
		}
	}
	sep := func() {
		if pretty {
			b.WriteString(",\n" + strings.Repeat("  ", level+1))
		} else {
			b.WriteString(", ")
		}
	}
	end := func(c byte, n int) {
		if pretty && n > 0 {
			b.WriteString("\n" + strings.Repeat("  ", level))
		}
		b.WriteByte(c)
	}
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case int:
		fmt.Fprint(b, x)
	case string:
		writeString(b, x)
	case []any:
		open('[', len(x))
		for i, e := range x {
			if i > 0 {
				sep()
			}
			writeJSON(b, e, pretty, level+1)
		}
		end(']', len(x))
	case object:
		open('{', len(x))
		for i, m := range x {
			if i > 0 {
				sep()
			}
			writeString(b, m.key)
			b.WriteString(": ")
			writeJSON(b, m.value, pretty, level+1)
		}
		end('}', len(x))
	default:
		panic(fmt.Sprintf("next: no JSON form for %T", v))
	}
}

// writeString is ensure_ascii's string: printable ASCII as it is, the five short escapes, every other rune as \uXXXX
// (a surrogate pair above the BMP). A byte that is not UTF-8 is the surrogate escape Python gives an undecodable byte of
// a file name (os.fsdecode).
func writeString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(b, `\u%04x`, 0xdc00+int(s[i]))
			i++
			continue
		}
		i += size
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r >= ' ' && r <= '~':
			b.WriteRune(r)
		case r > 0xffff:
			r -= 0x10000
			fmt.Fprintf(b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			fmt.Fprintf(b, `\u%04x`, r)
		}
	}
	b.WriteByte('"')
}

func strOrNull(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func boolOrNull(p *bool) any {
	if p == nil {
		return nil
	}
	return *p
}

func strings2any(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// value is the task's dict in its shape's key order, blocked_by last when classify added it.
func (inf Info) value() object {
	head := object{{"id", inf.ID}, {"path", inf.Path}, {"goal", inf.Goal}, {"depends_on", inf.DependsOn},
		{"consumes", inf.Consumes}, {"produces", inf.Produces}, {"acceptance", strOrNull(inf.Acceptance)},
		{"human_observed", inf.HumanObserved}, {"done", inf.Done}, {"unproven", strOrNull(inf.Unproven)}}
	var o object
	if inf.shape == shapeLoad {
		o = append(head, member{"unsigned_human_proof", strings2any(inf.UnsignedHumanProof)},
			member{"stopped_by", strOrNull(inf.StoppedBy)}, member{"foreign", inf.Foreign},
			member{"terminal_stop", strOrNull(inf.TerminalStop)}, member{"blocked_on", strOrNull(inf.BlockedOn)})
	} else {
		var dup any
		if inf.Duplicate != nil {
			dup = strings2any(inf.Duplicate)
		}
		o = append(head, member{"stopped_by", strOrNull(inf.StoppedBy)}, member{"blocked_on", strOrNull(inf.BlockedOn)},
			member{"unreadable", inf.Unreadable}, member{"unsigned_human_proof", strings2any(inf.UnsignedHumanProof)},
			member{"duplicate", dup}, member{"foreign", inf.Foreign})
	}
	// Keep the reason machine-readable. Work-next must not infer a choice
	// from a substring of the task owner's prose.
	if inf.decision != nil && inf.StoppedBy != nil {
		o = append(o, member{"awaiting_decision", true})
	}
	if inf.hasBlockedBy {
		o = append(o, member{"blocked_by", strings2any(inf.BlockedBy)})
	}
	return o
}

func infoList(list []Info) []any {
	out := make([]any, len(list))
	for i, inf := range list {
		out[i] = inf.value()
	}
	return out
}
