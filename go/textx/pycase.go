package textx

import (
	"math/big"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// SpaceClass is Python's `\s` for str patterns (and str.isspace) as an RE2 class body.
const SpaceClass = `\t-\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// LowerIn is the text for Lower.
type LowerIn struct{ Text string }

// LowerOut holds the lowered text.
type LowerOut struct{ Text string }

// Lower is str.lower(): the simple mapping of Go's tables (newer Unicode than x/text's) plus the two
// full-mapping cases Python has: U+0130 becomes "i" + U+0307, and a capital sigma at the end of a word is final.
func Lower(in LowerIn) LowerOut {
	rs := []rune(in.Text)
	var b strings.Builder
	for i, r := range rs {
		switch {
		case r == 0x130:
			b.WriteString("i̇")
		case r == 0x3A3:
			if finalSigma(rs, i) {
				b.WriteRune('ς')
			} else {
				b.WriteRune('σ')
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return LowerOut{Text: b.String()}
}

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func isCaseIgnorable(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) ||
		strings.ContainsRune("'.:··՟״‘’․‧︓﹒﹕＇．：", r)
}

func finalSigma(rs []rune, i int) bool {
	before := false
	for j := i - 1; j >= 0; j-- {
		if isCaseIgnorable(rs[j]) {
			continue
		}
		before = isCased(rs[j])
		break
	}
	if !before {
		return false
	}
	for j := i + 1; j < len(rs); j++ {
		if isCaseIgnorable(rs[j]) {
			continue
		}
		return !isCased(rs[j])
	}
	return true
}

// UpperIn is the text for Upper.
type UpperIn struct{ Text string }

// UpperOut holds the raised text.
type UpperOut struct{ Text string }

// Upper is str.upper(): full case mapping, so U+00DF becomes "SS".
func Upper(in UpperIn) UpperOut {
	var b strings.Builder
	for _, r := range in.Text {
		// x/text knows the multi-letter mappings (U+00DF); Go's tables know the newer simple ones.
		if u := cases.Upper(language.Und).String(string(r)); u != string(r) {
			b.WriteString(u)
		} else {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return UpperOut{Text: b.String()}
}

// IntIn is a string of Unicode decimal digits.
type IntIn struct{ Digits string }

// IntOut is int(Digits); OK is false for an empty string or a rune that is not `\d`.
type IntOut struct {
	Value *big.Int
	OK    bool
}

// Int is int(str) for a string of Unicode decimal digits: each rune's value is its place in
// its run of consecutive decimal digits (the tables hold the runs of ten).
func Int(in IntIn) IntOut {
	if in.Digits == "" {
		return IntOut{}
	}
	n, ten := new(big.Int), big.NewInt(10)
	for _, r := range in.Digits {
		if !IsDigit(r) {
			return IntOut{}
		}
		start := r
		for IsDigit(start - 1) {
			start--
		}
		n.Mul(n, ten)
		n.Add(n, big.NewInt(int64(r-start)%10))
	}
	return IntOut{Value: n, OK: true}
}

// CasefoldIn is the text for Casefold.
type CasefoldIn struct{ Text string }

// CasefoldOut holds the folded text.
type CasefoldOut struct{ Text string }

// Casefold is str.casefold(): full case folding (U+00DF becomes "ss").
func Casefold(in CasefoldIn) CasefoldOut {
	return CasefoldOut{Text: cases.Fold().String(in.Text)}
}
