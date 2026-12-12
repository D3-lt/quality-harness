package lint

import (
	"os"

	"adrlint/corpus"
	"adrlint/recordfs"
)

// The record-placement and path helpers live in recordfs, shared with adr-next; these keep adr-lint's call sites.

type recognition = recordfs.Recognition

func homeShown(env corpus.Env, p string) string {
	return recordfs.HomeShown(recordfs.HomeShownIn{Env: env, Path: p}).Text
}

// gateIdentity names the gate adr-lint, or the running binary's name when no plugin root is set.
func gateIdentity(env corpus.Env) string {
	exe, _ := os.Executable()
	return recordfs.GateIdentity(recordfs.GateIdentityIn{Env: env, Tool: "adr-lint", Exe: exe}).Text
}

func osReason(err error) string { return recordfs.OSReason(recordfs.OSReasonIn{Err: err}).Text }

func gitRoot(env corpus.Env, d string) string {
	return recordfs.GitRoot(recordfs.GitRootIn{Env: env, Dir: d}).Root
}

func recognisedAsRecord(env corpus.Env, path, text, root string) recognition {
	return recordfs.RecognisedAsRecord(recordfs.RecognisedIn{Env: env, Path: path, Text: text, Root: root})
}

func pyPath(s string) string    { return recordfs.PyPath(recordfs.PathIn{Path: s}).Path }
func pyName(p string) string    { return recordfs.PyName(recordfs.PathIn{Path: p}).Path }
func pyParent(p string) string  { return recordfs.PyParent(recordfs.PathIn{Path: p}).Path }
func pyStem(name string) string { return recordfs.PyStem(recordfs.PathIn{Path: name}).Path }
func pyJoin(a, b string) string { return recordfs.PyJoin(recordfs.JoinIn{A: a, B: b}).Path }
func withSuffix(p, s string) string {
	return recordfs.WithSuffix(recordfs.WithSuffixIn{Path: p, Suffix: s}).Path
}
