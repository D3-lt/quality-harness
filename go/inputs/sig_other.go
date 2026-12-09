//go:build !linux && !darwin

package inputs

// StatSig is unavailable here: every read input is read and hashed again at validation.
func StatSig(string) string { return "" }
