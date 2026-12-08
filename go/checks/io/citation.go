package checksio

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"adrlint/corpus"
	"adrlint/report"
)

const permanentBasisForms = "`(permanent: boundary: <reason>)` or " +
	"(permanent: fact: <claim>; citation: file `<repository-path>:<line>`), " +
	"citation: version `<name>@<version>` or citation: url https://<host>[/<path>]"

var fileCitationLineRe = reMust(`^[1-9]\p{Nd}*$`)

func excerpt(text string) string {
	flat := strings.Join(pyFields(text), " ")
	rs := []rune(flat)
	if len(rs) <= 60 {
		return flat
	}
	return string(rs[:59]) + "…"
}

func permanentAdvice(errs *report.Findings, record, entry, detail string) {
	prefix, where := "", ""
	if record != "" {
		prefix = record + ": "
	}
	if entry != "" {
		where = " in `" + excerpt(entry) + "`"
	}
	errs.Advise(fmt.Sprintf("%spermanent basis%s: %s. Accepted forms: %s", prefix, where, detail, permanentBasisForms))
}

// FileCitationIn is _check_permanent_file_citation's input.
type FileCitationIn struct {
	World   World
	Receipt string
	Record  string
	Entry   string
	Errors  *report.Findings
}

// FileCitationOut returns the collector.
type FileCitationOut struct{ Findings *report.Findings }

func excName(err error) string {
	switch {
	case err == nil:
		return "OSError"
	case isNotExist(err):
		return "FileNotFoundError"
	case strings.Contains(err.Error(), "permission"):
		return "PermissionError"
	}
	return "OSError"
}

// CheckPermanentFileCitation is _check_permanent_file_citation (adr-lint 881): advise unless the receipt locates
// a readable repository-candidate line.
func CheckPermanentFileCitation(in FileCitationIn) FileCitationOut {
	errs := collector(in.Errors)
	w := in.World
	advice := func(detail string) FileCitationOut {
		permanentAdvice(errs, in.Record, in.Entry, detail)
		return FileCitationOut{Findings: errs}
	}
	receipt := in.Receipt
	cut := strings.LastIndex(receipt, ":")
	pathText, lineText := "", ""
	if cut >= 0 {
		pathText, lineText = receipt[:cut], receipt[cut+1:]
	}
	if cut < 0 || !fileCitationLineRe.MatchString(lineText) {
		return advice(fmt.Sprintf("file citation `%s` must end in a positive decimal line number", receipt))
	}
	normalized := strings.ReplaceAll(pathText, "\\", "/")
	parts := strings.Split(normalized, "/")
	absolute := driveRe.MatchString(pathText) || strings.HasPrefix(pathText, "/") || strings.HasPrefix(pathText, "\\")
	if absolute || normalized == "" || contains(parts, "") || contains(parts, ".") || contains(parts, "..") {
		return advice(fmt.Sprintf("file citation `%s` leaves the repository or is not repository-relative", receipt))
	}
	tracked := w.Corpus.Tracked()
	if w.Root == "" || !tracked.OK {
		return advice(fmt.Sprintf("could not validate file citation `%s` because git could not provide repository candidates", receipt))
	}
	found := false
	for _, p := range tracked.Paths {
		if strings.ReplaceAll(p, "\\", "/") == normalized {
			found = true
			break
		}
	}
	if !found {
		return advice(fmt.Sprintf("file citation `%s` is not a repository candidate (tracked or untracked and non-ignored)", receipt))
	}
	candidate := w.abs(normalized)
	rootR, e1 := w.Env.Resolve(corpus.ResolveIn{Path: w.Root})
	candR, e2 := w.Env.Resolve(corpus.ResolveIn{Path: candidate})
	if err := firstErr(e1, e2); err != nil {
		return advice(fmt.Sprintf("could not validate file citation `%s` (%s)", receipt, excName(err)))
	}
	if candR.Path != rootR.Path && !strings.HasPrefix(candR.Path, rootR.Path+"/") {
		return advice(fmt.Sprintf("file citation `%s` leaves the repository through its resolved path", receipt))
	}
	st, err := w.Env.Stat(corpus.StatIn{Path: candidate})
	if err != nil {
		if isNotExist(err) {
			return advice(fmt.Sprintf("file citation `%s` is a repository candidate but is absent from the working tree", receipt))
		}
		return advice(fmt.Sprintf("could not read file citation `%s` (%s)", receipt, excName(err)))
	}
	if st.IsDir {
		return advice(fmt.Sprintf("could not read file citation `%s` (IsADirectoryError)", receipt))
	}
	data, err := w.Env.ReadFile(corpus.ReadFileIn{Path: candidate})
	if err != nil {
		if isNotExist(err) || errorsIsNotExist(err) {
			return advice(fmt.Sprintf("file citation `%s` is a repository candidate but is absent from the working tree", receipt))
		}
		return advice(fmt.Sprintf("could not read file citation `%s` (%s)", receipt, excName(err)))
	}
	if !utf8.Valid(data.Data) {
		return advice(fmt.Sprintf("could not read file citation `%s` (UnicodeDecodeError)", receipt))
	}
	lines := splitlines(string(data.Data))
	if utf8.RuneCountInString(lineText) > 1000 {
		return advice(fmt.Sprintf("file citation line number is too large to resolve (%d digits)", utf8.RuneCountInString(lineText)))
	}
	if n := digitsValue(lineText); n > len(lines) {
		return advice(fmt.Sprintf("file citation `%s` names line %s, but that line does not exist", receipt, pyIntString(lineText)))
	}
	return FileCitationOut{Findings: errs}
}

func errorsIsNotExist(err error) bool {
	return err != nil && strings.Contains(err.Error(), fs.ErrNotExist.Error())
}

var _ = path.Base
