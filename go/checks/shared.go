package checks

// One-line delegations to the shared implementations: text rules live in package textx,
// record rules in package grammar; checks keeps no private copy of either.

import (
	"math/big"
	"strings"

	unorm "golang.org/x/text/unicode/norm"

	"adrlint/grammar"
	"adrlint/textx"
)

const pySpaceClass = textx.SpaceClass

func pyStrip(s string) string    { return textx.Strip(textx.StripIn{Text: s}).Text }
func pyFields(s string) []string { return strings.FieldsFunc(s, textx.IsSpace) }
func pySplitlines(s string) []string {
	return textx.Splitlines(textx.SplitlinesIn{Text: s}).Lines
}
func pyLower(s string) string { return textx.Lower(textx.LowerIn{Text: s}).Text }
func pyUpper(s string) string { return textx.Upper(textx.UpperIn{Text: s}).Text }
func clipped(text string, width int) string {
	return textx.Clipped(textx.ClippedIn{Text: text, Width: width}).Text
}
func pyInt(s string) *big.Int { return textx.Int(textx.IntIn{Digits: s}).Value }
func allNd(s string) bool     { return textx.Int(textx.IntIn{Digits: s}).OK }

// nfkcFold is unicodedata.normalize("NFKC", s).
func nfkcFold(s string) string { return unorm.NFKC.String(s) }

func wordTIDs(s string) []string { return grammar.WordTIDs(grammar.WordTIDsIn{Text: s}).IDs }
func idMatches(tid, stem string) bool {
	return grammar.IDMatches(grammar.IDMatchesIn{ID: tid, Stem: stem}).Matches
}
func splitDependencies(value string) (qualified, local []string) {
	o := grammar.SplitDependencies(grammar.SplitDependenciesIn{Value: value})
	return o.Qualified, o.Local
}

// sectionLines is sections_of(text).get(name): the LAST section of that name.
func sectionLines(text, name string) []string {
	var got []string
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		if s.Heading == name {
			got = s.Lines
		}
	}
	return got
}
