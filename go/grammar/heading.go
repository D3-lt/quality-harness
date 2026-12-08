package grammar

type HeadingIn struct{ Line string }
type HeadingOut struct {
	Text string
	OK   bool
}

// Heading is _HEADING `^## (.+?)\s*$` on a line without breaks: the heading text, trailing whitespace dropped.
func Heading(in HeadingIn) HeadingOut {
	t, ok := heading(in.Line)
	return HeadingOut{t, ok}
}
