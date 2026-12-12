package hooks

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A nil history answer leaves the per-path lookup to the dispatcher. A
// successful search with no matching catalogue supplies an empty argument.
type historyAnswer struct {
	catalog string
	wasFile *bool
}
type historyTarget struct {
	file, own  string
	candidates []string
}

type historyGit func(args []string, stdin string) (string, bool)

func archiveHistory(ctx context.Context, files []string, deadline float64) map[string]*historyAnswer {
	answers := map[string]*historyAnswer{}
	gitAt := func(dir string) historyGit {
		return func(args []string, input string) (string, bool) {
			remaining := deadline - nowMs()
			if remaining < 1000 {
				return "", false
			}
			result := shkRunLimited(ctx, "git", append([]string{"-C", dir, "--literal-pathspecs"}, args...), input, time.Duration(min(remaining, 3000))*time.Millisecond, environ(gitEnv(nil)), 4<<20)
			return result.stdout, result.err == nil && result.status == 0 && !result.timedOut && !result.outputExceeded && !result.cleanupUnconfirmed
		}
	}
	roots := map[string]string{}
	groups := map[string][]historyTarget{}
	var ordered []string
	for _, file := range files {
		if ctx.Err() != nil {
			return answers
		}
		parent := nearestExistingDirectory(filepath.Dir(file))
		if parent == "" {
			continue
		}
		dir := canonical(parent)
		root, ok := roots[dir]
		if !ok {
			if found, ran := gitAt(dir)([]string{"rev-parse", "--show-toplevel"}, ""); ran {
				root = canonical(strings.TrimSpace(found))
			}
			roots[dir] = root
		}
		if root == "" {
			continue
		}
		rel, err := filepath.Rel(root, filepath.Join(dir, relPath(parent, file)))
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			continue
		}
		rel = filepath.ToSlash(rel)
		target := historyTarget{file: file}
		for p := rel; p != "." && p != "/"; p = path.Dir(p) {
			target.candidates = append(target.candidates, p+"/README.md")
		}
		if ext := path.Ext(rel); len(ext) > 1 && !strings.EqualFold(ext, ".md") {
			target.own = rel
		}
		if _, ok := groups[root]; !ok {
			ordered = append(ordered, root)
		}
		groups[root] = append(groups[root], target)
	}
	for _, root := range ordered {
		lookupHistory(root, groups[root], gitAt(root), answers)
	}
	return answers
}

var baseSeparator = regexp.MustCompile(`[ \t\n\r\v\f,]+`)
var baseRevision = regexp.MustCompile(`^[A-Za-z0-9._/^~-]{1,200}$`)

func historyBases() []string {
	var bases []string
	for _, base := range baseSeparator.Split(os.Getenv("QUALITY_HARNESS_HISTORY_BASES"), -1) {
		if baseRevision.MatchString(base) && !strings.HasPrefix(base, "-") {
			bases = append(bases, base)
		}
	}
	if len(bases) == 0 {
		return []string{"HEAD"}
	}
	return bases
}

var historyRow = regexp.MustCompile("(?s)^([0-9]{6}) (\\w+) ([a-f0-9]+)\t(.+)$")

func lookupHistory(root string, files []historyTarget, git historyGit, answers map[string]*historyAnswer) {
	var names, ids []string
	own := map[string]bool{}
	for _, f := range files {
		names = append(names, f.candidates...)
		if f.own != "" {
			own[f.own] = true
			names = append(names, f.own)
		}
	}
	names = dcOrdered(names)
	// Bound each argv separately so a large pass still shares Git lookups.
	// Keep room for quoting and the fixed arguments on Windows.
	var chunks [][]string
	start, cost := 0, 0
	for i, name := range names {
		size := utf16Len(name) + 3
		if size > 16000 {
			return
		}
		if cost+size > 16000 {
			chunks = append(chunks, names[start:i])
			start, cost = i, 0
		}
		cost += size
	}
	if start < len(names) {
		chunks = append(chunks, names[start:])
	}
	var byBase []map[string]string
	held := map[string]bool{}
	for _, base := range historyBases() {
		var rows strings.Builder
		for _, chunk := range chunks {
			tree, ok := git(append([]string{"ls-tree", "-r", "-z", "--full-tree", base, "--"}, chunk...), "")
			if !ok || tree != "" && !strings.HasSuffix(tree, "\x00") || rows.Len()+len(tree) > 4<<20 {
				return
			}
			rows.WriteString(tree)
		}
		blobs := map[string]string{}
		for row := range strings.SplitSeq(rows.String(), "\x00") {
			if row == "" {
				continue
			}
			parts := historyRow.FindStringSubmatch(row)
			if parts == nil {
				return
			}
			if parts[2] != "blob" {
				continue
			}
			if own[parts[4]] {
				held[parts[4]] = true
				continue
			}
			if strings.HasPrefix(parts[1], "100") {
				blobs[parts[4]] = parts[3]
				ids = append(ids, parts[3])
			}
		}
		byBase = append(byBase, blobs)
	}
	catalogs := map[string]bool{}
	if len(ids) > 0 {
		ids = dcOrdered(ids)
		data, ok := git([]string{"cat-file", "--batch"}, strings.Join(ids, "\n")+"\n")
		if !ok {
			return
		}
		for _, id := range ids {
			header, rest, found := strings.Cut(data, "\n")
			sizeText, matched := strings.CutPrefix(header, id+" blob ")
			size, err := strconv.Atoi(sizeText)
			if !found || !matched || err != nil || size < 0 || size >= len(rest) || rest[size] != '\n' {
				return
			}
			catalogs[id] = isArchiveCatalog(rest[:size])
			data = rest[size+1:]
		}
		if data != "" {
			return
		}
	}
	for _, f := range files {
		answer := &historyAnswer{}
		if f.own != "" {
			wasFile := held[f.own]
			answer.wasFile = &wasFile
		}
	search:
		for _, blobs := range byBase {
			for _, candidate := range f.candidates {
				if catalogs[blobs[candidate]] {
					answer.catalog = filepath.Join(root, filepath.FromSlash(candidate))
					break search
				}
			}
		}
		answers[f.file] = answer
	}
}
