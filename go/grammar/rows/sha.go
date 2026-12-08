package rows

import (
	"regexp"
	"strings"

	"adrlint/corpus"
	"adrlint/textx"
)

// Date is a calendar day; the zero value means "not given".
type Date struct{ Y, M, D int }

type RowShaIn struct{ Row string }
type RowShaOut struct {
	Sha   string
	Found bool
}

// RowSha is row_sha: the sha field of a Verification Log row (`- date · sha · ...`).
func RowSha(in RowShaIn) RowShaOut {
	fields := strings.Split(pyStrip(in.Row), " · ")
	if len(fields) > 2 {
		return RowShaOut{Sha: fields[1], Found: true}
	}
	return RowShaOut{}
}

// ShaFitsIn: HasSha false is Python's None. Format is "sha1", "sha256" or "" (could not be read).
type ShaFitsIn struct {
	Sha    string
	HasSha bool
	Format string
}
type ShaFitsOut struct{ Fits bool }

// ShaFits is sha_fits: only a SHA-1 repository narrows a sha, to 40 hex characters (code points) before a dirty star.
func ShaFits(in ShaFitsIn) ShaFitsOut {
	if !in.HasSha || in.Sha == "no-git" || in.Format != "sha1" {
		return ShaFitsOut{Fits: true}
	}
	return ShaFitsOut{Fits: runeCount(strings.TrimRight(in.Sha, "*")) <= 40}
}

var dateLead = regexp.MustCompile(py(`^- ({D}{4})-({D}{2})-({D}{2}) · `))

// DateProblemIn: Today wins when set, else the day of Env's clock (nil means the real process).
type DateProblemIn struct {
	Line  string
	Today Date
	Env   corpus.Env
}
type DateProblemOut struct {
	Problem string
	Found   bool
}

// RowDateProblem is row_date_problem: why a log row's date cannot be one adr-verify wrote.
func RowDateProblem(in DateProblemIn) DateProblemOut {
	m := dateLead.FindStringSubmatch(pyStrip(in.Line))
	if m == nil {
		return DateProblemOut{}
	}
	shown := string([]rune(m[0])[2:12])
	y, mo, d := digits(m[1]), digits(m[2]), digits(m[3])
	if y < 1 || mo < 1 || mo > 12 || d < 1 || d > daysIn(y, mo) {
		return DateProblemOut{"is dated " + shown + ", a day that does not exist", true}
	}
	today := in.Today
	if today == (Date{}) {
		env := in.Env
		if env == nil {
			env = corpus.Real{}
		}
		t := env.Now(corpus.NowIn{}).Time
		today = Date{t.Year(), int(t.Month()), t.Day()}
	}
	if ordinal(Date{y, mo, d}) > ordinal(today)+1 {
		return DateProblemOut{"is dated " + shown + ", after today", true}
	}
	return DateProblemOut{}
}

func digits(s string) int {
	return int(textx.Int(textx.IntIn{Digits: s}).Value.Int64())
}

func daysIn(y, m int) int {
	switch m {
	case 2:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case 4, 6, 9, 11:
		return 30
	}
	return 31
}

// ordinal is days since 0001-01-01 (proleptic Gregorian, as datetime.date).
func ordinal(d Date) int {
	y := d.Y - 1
	n := y*365 + y/4 - y/100 + y/400
	for m := 1; m < d.M; m++ {
		n += daysIn(d.Y, m)
	}
	return n + d.D
}
