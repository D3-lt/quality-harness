package next

import (
	"os"
	"path/filepath"
	"strings"

	"adrlint/corpus"
)

// Git writes a new index and renames it into place. Compare file identity
// as well as metadata, even on a fresh checkout with coarse timestamps.
type scanIndex struct {
	path    string
	file    os.FileInfo
	gitfile os.FileInfo
}

func (r *run) scanIndex(root string) (scanIndex, bool) {
	dot := filepath.Join(root, ".git")
	marker, ok := r.stat(dot)
	if !ok {
		return scanIndex{}, false
	}
	index := scanIndex{path: filepath.Join(dot, "index")}
	if !marker.IsDir {
		// Linked worktrees and submodules have their own index. Ask Git
		// once, then also check the pointer before reusing its answer.
		file, err := os.Stat(dot)
		if err != nil || !file.Mode().IsRegular() {
			return scanIndex{}, false
		}
		index.gitfile = file
		out, err := r.env.Git(corpus.GitIn{Dir: root, Args: []string{"rev-parse", "--git-path", "index"}})
		p := strings.TrimSuffix(strings.TrimSuffix(out.Stdout, "\n"), "\r")
		if err != nil || out.Code != 0 || p == "" || strings.ContainsAny(p, "\x00\r\n\ufffd") {
			return scanIndex{}, false
		}
		index.path = filepath.FromSlash(p)
		if !filepath.IsAbs(index.path) {
			index.path = filepath.Join(root, index.path)
		}
	}
	file, err := os.Stat(index.path)
	if err != nil || !file.Mode().IsRegular() {
		return scanIndex{}, false
	}
	index.file = file
	return index, true
}

func (index scanIndex) current(root string) bool {
	same := func(path string, before os.FileInfo) bool {
		now, err := os.Stat(path)
		return err == nil && now.Size() == before.Size() && now.Mode() == before.Mode() &&
			now.ModTime().Equal(before.ModTime()) && os.SameFile(before, now)
	}
	return same(index.path, index.file) && (index.gitfile == nil || same(filepath.Join(root, ".git"), index.gitfile))
}
