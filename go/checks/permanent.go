package checks

import (
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"adrlint/textx"
)

const permanentBasisForms = "`(permanent: boundary: <reason>)` or " +
	"(permanent: fact: <claim>; citation: file `<repository-path>:<line>`), " +
	"citation: version `<name>@<version>` or citation: url https://<host>[/<path>]"

// FileCitation is a `file` receipt this text-only check cannot judge: it needs the
// repository. TODO corpus: main resolves it with _check_permanent_file_citation (adr-lint 881).
type FileCitation struct {
	Receipt string `json:"receipt"`
	Record  string `json:"record"`
	Entry   string `json:"entry"`
}

// PermanentIn is check_permanent_disposition's input: the entry text inside the
// parentheses, and the record's file name.
type PermanentIn struct {
	Inner  string `json:"inner"`
	Record string `json:"record"`
}

// PermanentOut: advice lines plus the file citation left for the corpus-backed step.
type PermanentOut struct {
	Findings
	FileCitations []FileCitation `json:"file_citations"`
}

var (
	// re.I on `citation`: Python also folds i with U+0131/U+0130.
	boundaryCitation = regexp.MustCompile(`;[` + pySpaceClass + `]*[cC][iIıİ][tT][aA][tT][iIıİ][oO][nN][` + pySpaceClass + `]*:`)
	legacyTyped      = regexp.MustCompile(`^[pP][eE][rR][mM][aA][nN][eE][nN][tT][` + pySpaceClass + `]*:[` + pySpaceClass + `]*(?:[bB][oO][uU][nN][dD][aA][rR][yY]|[fF][aA][cC][tT])[` + pySpaceClass + `]*:`)
	fileReceipt      = regexp.MustCompile("^file `([^`\n]+)`$")
	versionReceipt   = regexp.MustCompile("^version `([^`\n]+)`$")
	ipvFuture        = regexp.MustCompile(`^v[0-9a-fA-F]+\..+$`)
	bracketNetloc    = regexp.MustCompile(`^\[[^\]]+\](?::[0-9]+)?$`)
	plainNetloc      = regexp.MustCompile(`^[^:]+(?::[0-9]+)?$`)
)

func excerpt(text string) string {
	flat := strings.Join(pyFields(text), " ")
	rs := []rune(flat)
	if len(rs) <= 60 {
		return flat
	}
	return string(rs[:59]) + "…"
}

func permanentAdvice(out *PermanentOut, record, detail, entry string) {
	prefix := ""
	if record != "" {
		prefix = record + ": "
	}
	where := ""
	if entry != "" {
		where = " in `" + excerpt(entry) + "`"
	}
	out.Advice = append(out.Advice, fmt.Sprintf("%spermanent basis%s: %s. Accepted forms: %s", prefix, where, detail, permanentBasisForms))
}

// CheckPermanentDisposition is check_permanent_disposition (adr-lint 1033), file
// citations aside (see FileCitation).
func CheckPermanentDisposition(in PermanentIn) PermanentOut {
	var out PermanentOut
	inner, record := in.Inner, in.Record
	const boundaryPrefix, factPrefix = "permanent: boundary:", "permanent: fact:"
	if strings.HasPrefix(inner, boundaryPrefix) {
		reason := pyStrip(inner[len(boundaryPrefix):])
		if reason == "" {
			permanentAdvice(&out, record, "a boundary needs a non-empty reason", inner)
		} else if boundaryCitation.MatchString(reason) {
			permanentAdvice(&out, record, "a boundary records this decision's choice and cannot carry a citation field", inner)
		}
		return out
	}
	if strings.HasPrefix(inner, factPrefix) {
		fact := inner[len(factPrefix):]
		const marker = "; citation:"
		if strings.Count(fact, marker) != 1 {
			permanentAdvice(&out, record, "a fact needs exactly one exact `; citation:` suffix and one typed receipt", inner)
			return out
		}
		at := strings.LastIndex(fact, marker)
		claim, receipt := fact[:at], fact[at+len(marker):]
		if pyStrip(claim) == "" {
			permanentAdvice(&out, record, "a fact needs a non-empty claim", inner)
			return out
		}
		if !strings.HasPrefix(receipt, " ") || strings.HasPrefix(receipt, "  ") {
			permanentAdvice(&out, record, "the citation suffix must be followed by exactly one typed receipt", inner)
			return out
		}
		receipt = receipt[1:]
		if m := fileReceipt.FindStringSubmatch(receipt); m != nil {
			out.FileCitations = append(out.FileCitations, FileCitation{Receipt: m[1], Record: record, Entry: inner})
			return out
		}
		if m := versionReceipt.FindStringSubmatch(receipt); m != nil {
			at := strings.LastIndex(m[1], "@")
			if at < 0 || pyStrip(m[1][:at]) == "" || pyStrip(m[1][at+1:]) == "" {
				permanentAdvice(&out, record, fmt.Sprintf("version citation `%s` needs a non-empty name and version", m[1]), inner)
			}
			return out
		}
		if strings.HasPrefix(receipt, "url ") {
			checkURLCitation(&out, receipt[4:], record, inner)
			return out
		}
		permanentAdvice(&out, record, "a fact citation must be one complete typed receipt: `file`, `version`, or `url`", inner)
		return out
	}
	if inner == "permanent" || !legacyTyped.MatchString(inner) {
		permanentAdvice(&out, record, "this legacy permanent disposition must classify itself as boundary or fact", inner)
	} else {
		permanentAdvice(&out, record, "the structural keywords and separators in a typed permanent disposition must be exact lowercase text", inner)
	}
	return out
}

var labelRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)

// urlSplit mirrors the parts of urllib.parse.urlsplit the check reads (Python 3.14):
// netloc, and the ValueErrors raised for brackets, NFKC netloc and port.
type urlParts struct {
	netloc   string
	hostname string // lower-cased, "" = None
	err      bool
}

func parseHTTPSNetloc(receipt string) urlParts {
	url := strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(receipt)
	rest := url[len("https://"):]
	end := strings.IndexAny(rest, "/?#")
	netloc := rest
	if end >= 0 {
		netloc = rest[:end]
	}
	p := urlParts{netloc: netloc}
	hasOpen, hasClose := strings.Contains(netloc, "["), strings.Contains(netloc, "]")
	if hasOpen != hasClose {
		p.err = true
		return p
	}
	if !isASCII(netloc) {
		n := strings.NewReplacer("@", "", ":", "", "#", "", "?", "").Replace(netloc)
		if n2 := nfkcFold(n); n2 != n && strings.ContainsAny(n2, "/?#@:") {
			p.err = true
			return p
		}
	}
	if hasOpen && hasClose {
		inner := netloc[strings.Index(netloc, "[")+1:]
		inner = inner[:strings.Index(inner, "]")]
		if strings.HasPrefix(inner, "v") {
			if !ipvFuture.MatchString(inner) {
				p.err = true
				return p
			}
		} else if a, e := netip.ParseAddr(inner); e != nil || a.Is4() {
			p.err = true
			return p
		}
	}
	hostinfo := netloc[strings.LastIndex(netloc, "@")+1:]
	var host, port string
	if i := strings.Index(hostinfo, "["); i >= 0 {
		b := hostinfo[i+1:]
		j := strings.Index(b, "]")
		if j < 0 {
			host, port = b, ""
		} else {
			host = b[:j]
			if k := strings.Index(b[j+1:], ":"); k >= 0 {
				port = b[j+1:][k+1:]
			}
		}
	} else if i := strings.Index(hostinfo, ":"); i >= 0 {
		host, port = hostinfo[:i], hostinfo[i+1:]
	} else {
		host = hostinfo
	}
	if port != "" {
		ascii := isASCII(port)
		digits := port != ""
		for _, r := range port {
			digits = digits && unicode.IsDigit(r)
		}
		if !(digits && ascii) {
			p.err = true
			return p
		}
		if len(strings.TrimLeft(port, "0")) > 5 || (len(strings.TrimLeft(port, "0")) == 5 && strings.TrimLeft(port, "0") > "65535") {
			p.err = true
			return p
		}
	}
	if host != "" {
		name, zone, hasZone := strings.Cut(host, "%")
		p.hostname = pyLower(name)
		if hasZone {
			p.hostname += "%" + zone
		}
	}
	return p
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func checkURLCitation(out *PermanentOut, receipt, record, entry string) {
	if !strings.HasPrefix(receipt, "https://") {
		permanentAdvice(out, record, fmt.Sprintf("URL citation `%s` must use the exact lowercase `https` scheme", receipt), entry)
		return
	}
	p := parseHTTPSNetloc(receipt)
	if p.err {
		permanentAdvice(out, record, fmt.Sprintf("URL citation `%s` is malformed", receipt), entry)
		return
	}
	bad := p.hostname == "" || strings.Contains(receipt, `\`)
	for _, r := range receipt {
		bad = bad || textx.IsSpace(r) || r < 32
	}
	if bad {
		permanentAdvice(out, record, fmt.Sprintf("URL citation `%s` must name a host", receipt), entry)
		return
	}
	if strings.Contains(p.netloc, "@") || strings.Contains(receipt, "?") || strings.Contains(receipt, "#") {
		permanentAdvice(out, record, fmt.Sprintf("URL citation `%s` must contain only an HTTPS host and optional path", receipt), entry)
		return
	}
	valid := false
	host := p.hostname
	if strings.Contains(host, ":") {
		m := bracketNetloc
		a, e := netip.ParseAddr(host)
		valid = m.MatchString(p.netloc) && e == nil && a.Is6()
	} else {
		m := plainNetloc.MatchString(p.netloc)
		trimmed := host
		if strings.HasSuffix(host, ".") {
			trimmed = host[:len(host)-1]
		}
		labels := strings.Split(trimmed, ".")
		valid = m
		for _, l := range labels {
			n := utf8.RuneCountInString(l)
			valid = valid && n > 0 && n <= 63 && labelRe.MatchString(l)
		}
	}
	if !valid {
		permanentAdvice(out, record, fmt.Sprintf("URL citation `%s` must name a syntactically valid HTTPS host", receipt), entry)
	}
}
