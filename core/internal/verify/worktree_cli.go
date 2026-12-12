package verify

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func campaignHome(root string, prepare bool) (string, error) {
	common, err := treeGit(root, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	common = strings.TrimSpace(common)
	if common == "" {
		return "", fmt.Errorf("git could not identify the common directory")
	}
	home := filepath.Join(resolved(from(root, common)), "qh-campaigns")
	if prepare {
		if err := os.MkdirAll(home, 0700); err != nil {
			return "", err
		}
	}
	if st, err := os.Lstat(home); err != nil || linkLike(st) || !st.IsDir() {
		return "", fmt.Errorf("unsafe campaigns directory")
	}
	return home, nil
}

// The ID is returned to an external process. An arbitrary path, symlink or
// fabricated owner outside that repository's campaign home is not an ID.
func ownedTree(id string) (*placement, error) {
	invalid := fmt.Errorf("not a campaign worktree owned by this repository")
	id, err := filepath.Abs(id)
	if err != nil || !campaignID.MatchString(filepath.Base(id)) || filepath.Base(filepath.Dir(id)) != "qh-campaigns" {
		return nil, invalid
	}
	if info, err := os.Lstat(id); err != nil || !info.IsDir() || linkLike(info) {
		return nil, invalid
	}
	file := filepath.Join(id, "owner.json")
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() || linkLike(info) {
		return nil, invalid
	}
	data, err := readFile(file)
	var owner treeOwner
	if err != nil || json.Unmarshal(data, &owner) != nil || owner.Parent <= 0 || !filepath.IsAbs(owner.Root) {
		return nil, invalid
	}
	home, err := campaignHome(owner.Root, false)
	if err != nil || pathKey(filepath.Dir(id)) != pathKey(home) {
		return nil, invalid
	}
	return &placement{id: id, root: owner.Root, dir: filepath.Join(id, "tree"), owner: owner, ended: true}, nil
}

const worktreeUsage = "usage: worktree build <root> [--owner <pid>] [--exclude <path>]... | add-owned <id> (--child|--group|--pid) <n> | remove <id> | sweep <root> | alive <pid>"

// WorktreeCLI exposes the same owned tree mechanism as isolated verification.
func WorktreeCLI(args []string) int { return worktreeRunCLI(args, os.Stdout, os.Stderr) }

func worktreeRunCLI(args []string, out, diagnostic io.Writer) int {
	usage := func() int { fmt.Fprintln(diagnostic, worktreeUsage); return 2 }
	fail := func(err error) int { fmt.Fprintln(diagnostic, "worktree:", err); return 2 }
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, worktreeUsage)
		return 0
	}
	if len(args) < 2 || args[1] == "" || len(args)%2 != 0 {
		return usage()
	}
	verb, target := args[0], args[1]
	emit := json.NewEncoder(out)
	emit.SetEscapeHTML(false)
	switch verb {
	case "alive":
		pid, err := strconv.ParseUint(target, 10, 31)
		if err != nil || len(args) != 2 {
			return usage()
		}
		if err := emit.Encode(map[string]bool{"alive": pid > 0 && pidState(int(pid)) != dead}); err != nil {
			return fail(err)
		}
	case "build":
		buildError := func(err error) int {
			if e := emit.Encode(map[string]string{"error": err.Error()}); e != nil {
				return fail(e)
			}
			return 2
		}
		root := resolved(target)
		owner := os.Getpid()
		exclude := map[string]bool{}
		for i := 2; i < len(args); i += 2 {
			switch args[i] {
			case "--owner":
				pid, err := strconv.ParseUint(args[i+1], 10, 31)
				if err != nil || pid == 0 {
					return usage()
				}
				owner = int(pid)
			case "--exclude":
				file, err := filepath.Abs(args[i+1])
				if err != nil {
					return buildError(err)
				}
				rel, err := filepath.Rel(root, filepath.Join(resolved(filepath.Dir(file)), filepath.Base(file)))
				if err == nil && filepath.IsLocal(rel) {
					exclude[rel] = true
				}
			default:
				return usage()
			}
		}
		start := time.Now()
		home, err := campaignHome(root, true)
		if err != nil {
			return buildError(err)
		}
		tree, err := buildTree(root, home, owner, exclude)
		if err != nil {
			return buildError(err)
		}
		if err := emit.Encode(map[string]any{"tree": tree.dir, "id": tree.id, "builtMs": time.Since(start).Milliseconds(), "overlaid": tree.overlaid}); err != nil {
			tree.dispose(diagnostic)
			return fail(err)
		}
	case "add-owned", "remove":
		if verb == "add-owned" && len(args) < 4 || verb == "remove" && len(args) != 2 {
			return usage()
		}
		tree, err := ownedTree(target)
		if err != nil {
			return fail(err)
		}
		if verb == "remove" {
			if err := removeTree(tree.root, tree.id); err != nil {
				return fail(err)
			}
			return 0
		}
		for i := 2; i < len(args); i += 2 {
			pid, err := strconv.ParseUint(args[i+1], 10, 31)
			if err != nil || pid == 0 {
				return usage()
			}
			switch args[i] {
			case "--child":
				tree.owner.Child = int(pid)
			case "--group":
				tree.owner.Groups = append(tree.owner.Groups, int(pid))
			case "--pid":
				tree.owner.PIDs = append(tree.owner.PIDs, int(pid))
			default:
				return usage()
			}
		}
		if err := tree.writeOwner(); err != nil {
			return fail(err)
		}
	case "sweep":
		if len(args) != 2 {
			return usage()
		}
		root := resolved(target)
		home, err := campaignHome(root, false)
		if err != nil {
			return 0
		}
		for _, message := range sweepTrees(root, home) {
			if err := emit.Encode(map[string]string{"said": message}); err != nil {
				return fail(err)
			}
		}
	default:
		return usage()
	}
	return 0
}
