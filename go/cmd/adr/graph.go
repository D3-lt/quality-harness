package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"adrlint/adrgraph"
	"adrlint/corpus"
	"adrlint/testlookup"
)

// graph runs `adr graph conflicts|candidates`: read only, no index lock, nothing written.
func (a *app) graph(args []string, say, warn func(string)) int {
	if len(args) != 2 || (args[1] != "conflicts" && args[1] != "candidates") {
		warn("usage: adr graph conflicts [--query <name>] | adr graph candidates [--live] (adr graph --help)\n")
		return 2
	}
	tracked := corpus.New(corpus.NewIn{Env: a.env, Root: a.top}).Tracked()
	lo, err := adrgraph.Load(adrgraph.LoadIn{Env: a.env, Top: a.top, Dir: a.rel, Tracked: tracked.Paths, TrackedOK: tracked.OK})
	if err != nil {
		warn("adr: could not read the corpus: " + err.Error() + "\n")
		return 2
	}
	if args[1] == "candidates" {
		out := adrgraph.Candidates(adrgraph.CandidatesIn{Graph: lo.Graph, Live: a.opts.live})
		b, err := json.MarshalIndent(out.Pairs, "", " ")
		if err != nil {
			warn("adr: " + err.Error() + "\n")
			return 2
		}
		say(string(b) + "\n")
		return 0
	}
	in := adrgraph.QueryIn{Graph: lo.Graph, Read: a.repoReader(), Memo: testlookup.NewMemo()}
	found, open := 0, len(lo.Unproven)
	var b strings.Builder
	for _, f := range lo.Unproven {
		b.WriteString(f.String() + "\n")
	}
	var summary []string
	ran := false
	for _, q := range adrgraph.Queries {
		if a.opts.query != "" && a.opts.query != q.Name {
			continue
		}
		ran = true
		n, u := 0, 0
		for _, f := range q.Run(in).Findings {
			b.WriteString(f.String() + "\n")
			if f.Unproven {
				u++
			} else {
				n++
			}
		}
		found, open = found+n, open+u
		summary = append(summary, fmt.Sprintf("# %s: %d contradiction(s), %d unproven", q.Name, n, u))
	}
	if !ran {
		warn(fmt.Sprintf("adr: no query %q (status, tests, ownership, graph, evidence)\n", a.opts.query))
		return 2
	}
	say(b.String() + strings.Join(summary, "\n") + "\n")
	switch {
	case found > 0:
		return 1
	case open > 0:
		return 3
	}
	return 0
}

// repoReader reads a repository-relative path; one that leaves the tree is refused (could not look, not missing).
func (a *app) repoReader() adrgraph.Reader {
	return func(rel string) (string, error) {
		clean := path.Clean(strings.ReplaceAll(rel, "\\", "/"))
		if path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || filepath.VolumeName(rel) != "" {
			return "", errors.New("the path leaves the repository")
		}
		out, err := a.env.ReadFile(corpus.ReadFileIn{Path: filepath.Join(a.top, filepath.FromSlash(clean))})
		if err != nil {
			return "", err
		}
		return string(out.Data), nil
	}
}
