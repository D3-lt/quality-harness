package inputs

import (
	"io/fs"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"adrlint/corpus"
)

// BatchGit sits below the input recorder. Lints still ask and record individual
// git show questions, but share the committed blobs of nearby task directories.
// Each group is loaded only on first use and lives for this batch alone.
type BatchGit struct {
	corpus.Env
	groups map[string]*taskGroup
	bytes  atomic.Int64
}

type taskGroup struct {
	dirs     []string
	argBytes int
	once     sync.Once
	root     string
	answers  map[string]string
}

// NewBatchGit plans only conventional <record>/tasks directories in the
// requested list. Other layouts keep using the ordinary git show.
func NewBatchGit(env corpus.Env, paths []string) *BatchGit {
	b := &BatchGit{Env: env, groups: make(map[string]*taskGroup)}
	for _, name := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR",
		"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS",
	} {
		if env.Getenv(corpus.GetenvIn{Name: name}).Set {
			return b
		}
	}
	byParent := make(map[string]*taskGroup)
	for _, file := range paths {
		if filepath.Ext(file) != ".md" {
			continue
		}
		abs, err := filepath.Abs(file)
		if err != nil {
			continue
		}
		parent := filepath.Dir(abs)
		dir := filepath.Join(strings.TrimSuffix(abs, ".md"), "tasks")
		// Keep the command line well inside the Windows limit, including quotes.
		n := len(dir) + 4
		if b.groups[dir] != nil || n > 16<<10 {
			continue
		}
		g := byParent[parent]
		if g == nil || len(g.dirs) >= 128 || g.argBytes+n > 16<<10 {
			g = &taskGroup{}
			byParent[parent] = g
		}
		g.argBytes += n
		g.dirs = append(g.dirs, dir)
		b.groups[dir] = g
	}
	return b
}

func (b *BatchGit) Git(in corpus.GitIn) (corpus.GitOut, error) {
	if len(in.Args) == 2 && in.Args[0] == "show" && in.Stdin == "" && in.Timeout == 0 && filepath.IsAbs(in.Dir) {
		if rel, ok := strings.CutPrefix(in.Args[1], "HEAD:"); ok && taskPath(rel) && strings.HasSuffix(rel, ".md") {
			dir := filepath.Join(in.Dir, filepath.FromSlash(path.Dir(rel)))
			if g := b.groups[dir]; g != nil {
				g.once.Do(func() {
					g.root = in.Dir
					g.answers = b.load(in.Dir, g.dirs)
				})
				if body, found := g.answers[rel]; found && g.root == in.Dir {
					return corpus.GitOut{Stdout: body}, nil
				}
			}
		}
	}
	return b.Env.Git(in)
}

func taskPath(s string) bool {
	return fs.ValidPath(s) && s != "." && !strings.ContainsAny(s, "\\\x00\x01\r\n\t\ufffd")
}

type taskBlob struct {
	rel, oid string
	size     int
}

func (b *BatchGit) load(root string, dirs []string) map[string]string {
	// A trailing slash asks ls-tree for the immediate children only. Inspect
	// lengths first so no unbounded blob is prefetched into the shared answer.
	args := []string{"--literal-pathspecs", "ls-tree", "-l", "-z", "--full-tree", "HEAD", "--"}
	wanted := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		rel, err := filepath.Rel(root, dir)
		rel = filepath.ToSlash(rel)
		if err != nil || !taskPath(rel) {
			return nil
		}
		wanted[rel] = true
		args = append(args, rel+"/")
	}
	tree, err := b.Env.Git(corpus.GitIn{Dir: root, Args: args})
	if err != nil || tree.Code != 0 || len(tree.Stdout) > 4<<20 {
		return nil
	}
	var blobs []taskBlob
	var request strings.Builder
	total := 0
	for rest := tree.Stdout; rest != ""; {
		entry, tail, ok := strings.Cut(rest, "\x00")
		if !ok {
			return nil
		}
		rest = tail
		meta, rel, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 4 || !wanted[path.Dir(rel)] {
			return nil
		}
		if fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") || !taskPath(rel) || !strings.HasSuffix(rel, ".md") {
			continue
		}
		size, err := strconv.Atoi(fields[3])
		oid := fields[2]
		if err != nil || size < 0 || (len(oid) != 40 && len(oid) != 64) || strings.Trim(oid, "0123456789abcdef") != "" {
			return nil
		}
		if size > 8<<20-total || len(blobs) >= 1024 {
			continue
		}
		total += size
		blobs = append(blobs, taskBlob{strings.Clone(rel), oid, size})
		request.WriteString(oid + "\n")
	}
	// Count names and framing too. Even empty files consume space in answers.
	if len(blobs) == 0 || b.bytes.Add(int64(total+len(tree.Stdout)+request.Len())) > 32<<20 {
		return nil
	}
	// Only validated object IDs enter the line protocol, never a filename.
	out, err := b.Env.Git(corpus.GitIn{Dir: root, Args: []string{"cat-file", "--batch"}, Stdin: request.String()})
	if err != nil || out.Code != 0 {
		return nil
	}
	return taskAnswers(blobs, out.Stdout)
}

func taskAnswers(blobs []taskBlob, raw string) map[string]string {
	answers := make(map[string]string, len(blobs))
	for _, blob := range blobs {
		size := strconv.Itoa(blob.size)
		rest, ok := strings.CutPrefix(raw, blob.oid+" blob "+size+"\n")
		if !ok || len(rest) <= blob.size || rest[blob.size] != '\n' {
			return nil
		}
		body := rest[:blob.size]
		raw = rest[blob.size+1:]
		// Env.Git decodes malformed UTF-8. Never trust a frame whose decoded body
		// no longer hashes to the requested object, or publish a partial batch.
		var digest string
		if len(blob.oid) == 64 {
			digest = Sum256("blob " + size + "\x00" + body)
		} else {
			digest = blobSHA([]byte(body))
		}
		if _, dup := answers[blob.rel]; dup || digest != blob.oid {
			return nil
		}
		answers[blob.rel] = body
	}
	if raw != "" {
		return nil
	}
	return answers
}
