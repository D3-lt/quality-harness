package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A report may come from another machine, so recognize drive, UNC and POSIX
// paths together. Replace known roots before hiding unknown absolute paths.
func probeDefaultScrubber(root string) func(string) string {
	home, _ := os.UserHomeDir()
	return probeScrubber(root, pluginRoot(), os.TempDir(), home)
}

var probeTokenHead = regexp.MustCompile("^(?:file:///?|[A-Za-z]:[\\\\/]|\\\\\\\\[^\\s'\"`)\\\\]+\\\\|//[^\\s'\"`)/]+/|/|~[\\\\/])[^\\s'\"`)\\\\/]")
var probeTokenPart = regexp.MustCompile("^[^\\s'\"`)]*")
var probeSpacePart = regexp.MustCompile("^[ \\t]+[^\\s'\"`)\\\\/]+[\\\\/][^\\s'\"`)]*")
var probeTmpSuffix = regexp.MustCompile(`^(?:[\\/][\w.\\/-]*)?$`)

func probeScrubber(root, plugin, tmp, home string) func(string) string {
	type rewrite struct{ original, shown string }
	prefixes := []rewrite{}
	for _, pair := range []rewrite{{root, "."}, {plugin, "<plugin>"}, {tmp, "<tmp>"}, {home, "<home>"}} {
		if pair.original == "" {
			continue
		}
		for _, s := range dcOrdered([]string{pair.original, posixListed(pair.original), strings.ReplaceAll(pair.original, "/", `\`)}) {
			prefixes = append(prefixes, rewrite{s, pair.shown})
		}
	}
	shortTmp := []string{}
	if home != "" && tmp != "" {
		resolved, _ := filepath.EvalSymlinks(tmp)
		for _, candidate := range []string{tmp, resolved} {
			if relative, err := filepath.Rel(home, candidate); err == nil && filepath.IsLocal(relative) && relative != "." {
				shortTmp = append(shortTmp, "~/"+posixListed(relative))
			}
		}
	}
	return func(s string) string {
		var b strings.Builder
		for i := 0; i < len(s); {
			if i > 0 {
				previous := s[i-1]
				if previous >= 'a' && previous <= 'z' || previous >= 'A' && previous <= 'Z' || previous >= '0' && previous <= '9' || strings.ContainsRune("_.\\/-", rune(previous)) || previous == '>' && (strings.HasSuffix(s[:i], "<tmp>") || strings.HasSuffix(s[:i], "<home>") || strings.HasSuffix(s[:i], "<plugin>") || strings.HasSuffix(s[:i], "<path>")) {
					b.WriteByte(s[i])
					i++
					continue
				}
			}
			rest := s[i:]
			matched := false
			for _, pair := range prefixes {
				if tail, ok := strings.CutPrefix(rest, pair.original); ok && (tail == "" || strings.ContainsRune("\\/ \r\n\t'\"`)", rune(tail[0]))) {
					b.WriteString(pair.shown)
					i += len(pair.original)
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			head := probeTokenHead.FindString(rest)
			if head == "" || i > 0 && s[i-1] == ':' && strings.HasPrefix(rest, "//") {
				b.WriteByte(s[i])
				i++
				continue
			}
			n := len(head)
			if i > 0 && strings.ContainsRune("'\"`", rune(s[i-1])) && rest[0] != '~' {
				if end := strings.IndexByte(rest, s[i-1]); end >= 0 && !strings.Contains(rest[:end], "\n") {
					b.WriteString("<path>")
					i += end
					continue
				}
			}
			n += len(probeTokenPart.FindString(rest[n:]))
			for {
				extra := probeSpacePart.FindString(rest[n:])
				if extra == "" {
					break
				}
				n += len(extra)
			}
			shown := "<path>"
			if rest[0] == '~' {
				shown = "~<path>"
				token := posixListed(rest[:n])
				for _, prefix := range shortTmp {
					if suffix, ok := strings.CutPrefix(token, prefix); ok && probeTmpSuffix.MatchString(suffix) && !strings.Contains(suffix+"/", "/../") {
						shown = "<tmp>" + rest[len(prefix):n]
						break
					}
				}
			}
			b.WriteString(shown)
			i += n
		}
		return b.String()
	}
}

func probeOneLine(s string) string {
	var b strings.Builder
	for _, c := range s {
		switch c {
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case c < 32 || c == 127:
				fmt.Fprintf(&b, `\x%02x`, c)
			case isInvisible(c):
				fmt.Fprintf(&b, `\u{%x}`, c)
			default:
				b.WriteRune(c)
			}
		}
	}
	return b.String()
}
