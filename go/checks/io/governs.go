package checksio

// GovernsIn is a record's text.
type GovernsIn struct{ Text string }

// GovernsOut is each `Governs:` declaration, read as CheckPointers reads it, and whether it leaves the tree.
type GovernsOut struct {
	Declarations []string
	Outside      []bool
}

// Governs exports the one reading of a record's Governs header, so a second reader does not re-derive it.
func Governs(in GovernsIn) GovernsOut {
	var out GovernsOut
	for _, d := range governsDeclarations(in.Text) {
		out.Declarations = append(out.Declarations, d)
		out.Outside = append(out.Outside, leavesTheTree(d))
	}
	return out
}

// MatcherIn is one declaration.
type MatcherIn struct{ Declaration string }
type MatcherOut struct{ Match func(path string) bool }

// Matcher answers whether a Governs declaration (a path, a directory or a glob) covers a tracked path, as
// CheckPointers decides it; built once per declaration.
func Matcher(in MatcherIn) MatcherOut { return MatcherOut{Match: declarationMatcher(in.Declaration)} }
