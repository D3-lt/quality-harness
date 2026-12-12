package testlookup

// MatchingBrace returns the byte index of the closing brace, or -1 if
// no matching brace could be found. Used to attribute a Swift run.
func MatchingBrace(text string, start int) int {
	if start < 0 {
		return -1
	}
	return matchingJSBrace(text, start)
}
