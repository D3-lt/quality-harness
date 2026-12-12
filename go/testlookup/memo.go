package testlookup

import (
	"regexp"
	"sync"
)

// Memo is the run-scoped read model of this package: what is a function of a text alone is built once per run
// (single-flight, so N workers do not build the same entry) and then only read. A nil *Memo builds every answer
// afresh; a run makes one with NewMemo and passes it down.
type Memo struct {
	res     onceMap[string, *regexp.Regexp]
	lex     onceMap[lexKey, *JSLex]
	mask    onceMap[maskKey, string]
	digests onceMap[digestKey, []digestEntry]
	heads   onceMap[string, [][]int]
	goFiles onceMap[string, goFile]
	pyFiles onceMap[string, PyOut]
}

// NewMemo is an empty run-scoped Memo.
func NewMemo() *Memo { return &Memo{} }

// Regexp compiles pattern once per run: a pattern built from data (a test name) is the same for every record
// that cites it.
func (m *Memo) Regexp(pattern string) *regexp.Regexp {
	if m == nil {
		return regexp.MustCompile(pattern)
	}
	return m.res.get(pattern, func() *regexp.Regexp { return regexp.MustCompile(pattern) })
}

type onceEntry[V any] struct {
	once sync.Once
	v    V
}

type onceMap[K comparable, V any] struct {
	mu sync.Mutex
	m  map[K]*onceEntry[V]
}

// get builds the value of k once, however many callers ask at the same time.
func (o *onceMap[K, V]) get(k K, build func() V) V {
	o.mu.Lock()
	if o.m == nil {
		o.m = map[K]*onceEntry[V]{}
	}
	e := o.m[k]
	if e == nil {
		e = &onceEntry[V]{}
		o.m[k] = e
	}
	o.mu.Unlock()
	e.once.Do(func() { e.v = build() })
	return e.v
}
