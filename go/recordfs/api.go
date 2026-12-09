package recordfs

import "adrlint/corpus"

// HomeShownIn names a path to show.
type HomeShownIn struct {
	Env  corpus.Env
	Path string
}

// HomeShownOut is the path as shown.
type HomeShownOut struct{ Text string }

// HomeShown is home_shown: a path under the home directory written with `~`, any other path as given.
func HomeShown(in HomeShownIn) HomeShownOut { return HomeShownOut{Text: homeShown(in.Env, in.Path)} }

// GateIdentityIn names the gate and where it runs from.
type GateIdentityIn struct {
	Env  corpus.Env
	Tool string // the gate's name, shown when ADR_LINT_PLUGIN_ROOT names the plugin root
	Exe  string // the running binary's path, "" when unknown; with no override its name and plugin root are shown
}

// GateIdentityOut is the identity line.
type GateIdentityOut struct{ Text string }

// GateIdentity is gate_identity: `<tool> <version> (<plugin root>)`, the version read from the plugin manifest.
func GateIdentity(in GateIdentityIn) GateIdentityOut {
	return GateIdentityOut{Text: gateIdentity(in.Env, in.Tool, in.Exe)}
}

// OSReasonIn carries the error to word.
type OSReasonIn struct{ Err error }

// OSReasonOut is the OS's words for it.
type OSReasonOut struct{ Text string }

// OSReason is os_reason: the OS's words, capitalised as strerror is.
func OSReason(in OSReasonIn) OSReasonOut { return OSReasonOut{Text: osReason(in.Err)} }

// GitRootIn names the directory to start from.
type GitRootIn struct {
	Env corpus.Env
	Dir string
}

// GitRootOut is the git root, "" for none.
type GitRootOut struct{ Root string }

// GitRoot is git_root: a `.git` found along the path, else git's answer.
func GitRoot(in GitRootIn) GitRootOut { return GitRootOut{Root: gitRoot(in.Env, in.Dir)} }

// RecognisedIn is a file as the caller names it, its text, and its git root ("" for none).
type RecognisedIn struct {
	Env              corpus.Env
	Path, Text, Root string
}

// RecognisedAsRecord is recognised_as_record (record.py 1113).
func RecognisedAsRecord(in RecognisedIn) Recognition {
	return recognisedAsRecord(in.Env, in.Path, in.Text, in.Root)
}

// PathIn is one path or name, spelled as Python's pathlib takes it.
type PathIn struct{ Path string }

// PathOut is the resulting path or name.
type PathOut struct{ Path string }

// JoinIn is the two halves of Path(a) / b.
type JoinIn struct{ A, B string }

// WithSuffixIn is a path and the suffix to put in place of its own.
type WithSuffixIn struct{ Path, Suffix string }

// PyPath is str(Path(s)).
func PyPath(in PathIn) PathOut { return PathOut{Path: pyPath(in.Path)} }

// PyName is Path.name.
func PyName(in PathIn) PathOut { return PathOut{Path: pyName(in.Path)} }

// PyParent is Path.parent.
func PyParent(in PathIn) PathOut { return PathOut{Path: pyParent(in.Path)} }

// PyStem is Path.stem of a name.
func PyStem(in PathIn) PathOut { return PathOut{Path: pyStem(in.Path)} }

// PyJoin is Path(a) / b.
func PyJoin(in JoinIn) PathOut { return PathOut{Path: pyJoin(in.A, in.B)} }

// WithSuffix is Path.with_suffix.
func WithSuffix(in WithSuffixIn) PathOut { return PathOut{Path: withSuffix(in.Path, in.Suffix)} }
