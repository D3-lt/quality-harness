package corpus

import (
	"errors"
	"time"
)

// ErrNotRegular is what ReadFile says of a path that exists and is neither a regular file nor a directory.
var ErrNotRegular = errors.New("not a regular file")

// Stream names an output stream of the process.
type Stream int

const (
	Stdout Stream = iota
	Stderr
)

// ErrUnscripted is what a Fake answers for a git call nobody scripted: a test that forgot one fails loudly.
var ErrUnscripted = errors.New("corpus: git call not scripted")

type ReadFileIn struct{ Path string }
type ReadFileOut struct{ Data []byte }

type StatIn struct{ Path string }
type StatOut struct {
	Size      int64
	IsDir     bool
	IsRegular bool
}

type ListDirIn struct{ Path string }

// Entry is one name in a directory.
type Entry struct {
	Name  string
	IsDir bool
}
type ListDirOut struct{ Entries []Entry } // sorted by name, byte (code point) order

// GitIn runs `git -C Dir Args...`. Zero Timeout means 10 seconds.
type GitIn struct {
	Dir     string
	Args    []string
	Stdin   string
	Timeout time.Duration
}

// GitOut is git's answer. A non-zero Code is an answer, not an error: the callers decide what it means.
// An error from Env.Git means git did not run or did not finish in time.
type GitOut struct {
	Stdout string
	Code   int
}

type GetenvIn struct{ Name string }
type GetenvOut struct {
	Value string
	Set   bool
}

// ResolveIn asks for the absolute path with symlinks resolved as far as the path exists (Python's
// Path.resolve(), non-strict): a path that does not exist yet still answers.
type ResolveIn struct{ Path string }
type ResolveOut struct{ Path string }

type MkdirAllIn struct{ Path string }

// AtomicWriteIn replaces Path with Data through a temp file beside it, named `<name>.<pid>.tmp`; a failed
// write removes the temp file and leaves Path as it was.
type AtomicWriteIn struct {
	Path string
	Data []byte
}

type WriteIn struct {
	Stream Stream
	Text   string
}

type NowIn struct{}
type NowOut struct{ Time time.Time }

// Env is everything outside. Real is the process; Fake is the test double. Errors for a missing path
// satisfy errors.Is(err, fs.ErrNotExist).
type Env interface {
	ReadFile(in ReadFileIn) (ReadFileOut, error)
	Stat(in StatIn) (StatOut, error)
	ListDir(in ListDirIn) (ListDirOut, error)
	Git(in GitIn) (GitOut, error)
	Getenv(in GetenvIn) GetenvOut
	Resolve(in ResolveIn) (ResolveOut, error)
	MkdirAll(in MkdirAllIn) error
	AtomicWrite(in AtomicWriteIn) error
	Write(in WriteIn) error
	Now(in NowIn) NowOut
}
