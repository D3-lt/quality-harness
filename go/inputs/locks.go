package inputs

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"adrlint/corpus"
)

// Only disjoint literal pathspecs are safe to combine. These are the two
// questions lockFromRow asks about a content-addressed lock.
var lockFile = regexp.MustCompile("^docs/adr/locks/[0-9a-f]{64}\\.lock$")
var lockFlags = [][]string{
	{"ls-files", "-z", "--cached", "--"},
	{"ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"},
}

func lockArgs(args []string) bool {
	for _, flags := range lockFlags {
		if len(args) == len(flags)+1 && slices.Equal(args[:len(flags)], flags) {
			return lockFile.MatchString(args[len(flags)])
		}
	}
	return false
}

// A group runs once on the worker that first needs it. The plan and its
// answers last only for one validation or one corpus query.
type lockPlan map[ID]func() map[ID]corpus.GitOut

func planLocks(env corpus.Env, ids []ID) lockPlan {
	if len(ids) < 2 {
		return nil
	}
	for _, key := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_CEILING_DIRECTORIES",
		"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS",
	} {
		if env.Getenv(corpus.GetenvIn{Name: key}).Set {
			return nil
		}
	}
	groups := map[string][]ID{}
	for _, id := range ids {
		if id.Kind != KindGit || !strings.HasSuffix(id.Key, ".lock") {
			continue
		}
		dir, args, stdin := ParseGitKey(id.Key)
		if stdin != "" || !filepath.IsAbs(dir) || len(dir) > 8<<10 || !lockArgs(args) {
			continue
		}
		prefix := strings.TrimSuffix(id.Key, args[len(args)-1])
		groups[prefix] = append(groups[prefix], id)
	}
	plan := lockPlan{}
	for prefix, group := range groups {
		// 128 fixed-length ASCII names take under 11 KiB of a Windows command line.
		for chunk := range slices.Chunk(group, 128) {
			if len(chunk) < 2 {
				continue
			}
			run := sync.OnceValue(func() map[ID]corpus.GitOut { return askLocks(env, prefix, chunk) })
			for _, id := range chunk {
				plan[id] = run
			}
		}
	}
	return plan
}

func (p lockPlan) get(id ID) (corpus.GitOut, bool) {
	if id.Kind == KindGit {
		if run := p[id]; run != nil {
			out, ok := run()[id]
			return out, ok
		}
	}
	return corpus.GitOut{}, false
}

// An omitted path gets its own query. Any extra or repeated record (a
// directory pathspec, unmerged index stages, etc.) rejects the whole batch.
func askLocks(env corpus.Env, prefix string, ids []ID) map[ID]corpus.GitOut {
	dir, args, _ := ParseGitKey(ids[0].Key)
	args = args[:len(args)-1]
	wanted := make(map[string]ID, len(ids))
	for _, id := range ids {
		name := id.Key[len(prefix):]
		wanted[name] = id
		args = append(args, name)
	}
	out, err := env.Git(corpus.GitIn{Dir: dir, Args: args, Timeout: GitTimeout(args)})
	if err != nil || out.Code != 0 {
		return nil
	}
	answers := make(map[ID]corpus.GitOut, len(ids))
	for data := out.Stdout; data != ""; {
		name, rest, terminated := strings.Cut(data, "\x00")
		id, ok := wanted[name]
		if !terminated || !ok {
			return nil
		}
		delete(wanted, name)
		answers[id] = corpus.GitOut{Stdout: name + "\x00"}
		data = rest
	}
	return answers
}

type lockBatchGit struct {
	corpus.Env
	plan lockPlan
}

// NewLockBatchGit shares a corpus query's lock listings below its individual
// input recorders. The inventory selects candidates only. Git still decides.
func NewLockBatchGit(env corpus.Env, root string, paths []string) corpus.Env {
	var ids []ID
	for _, name := range paths {
		if !lockFile.MatchString(name) {
			continue
		}
		for _, flags := range lockFlags {
			in := corpus.GitIn{Dir: root, Args: slices.Concat(flags, []string{name})}
			ids = append(ids, ID{KindGit, gitKey(in)})
		}
	}
	plan := planLocks(env, ids)
	if len(plan) == 0 {
		return env
	}
	return &lockBatchGit{env, plan}
}

func (b *lockBatchGit) Git(in corpus.GitIn) (corpus.GitOut, error) {
	if in.Stdin == "" && in.Timeout == GitTimeout(in.Args) && lockArgs(in.Args) {
		if out, ok := b.plan.get(ID{KindGit, gitKey(in)}); ok {
			return out, nil
		}
	}
	return b.Env.Git(in)
}
