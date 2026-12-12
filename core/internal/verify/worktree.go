package verify

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/D3-lt/quality-harness/core/hooks"
)

const pathBefore = "\"'`;&|()<>=:"
const pathAfter = "/\"'`;&|()<>"

func namesCheckout(command string, spellings []string, windows bool) string {
	normalize := func(text string) string {
		if windows {
			return strings.ToLower(portable(text))
		}
		return text
	}
	command = normalize(command)
	for _, spelling := range spellings {
		bare := strings.TrimRight(normalize(spelling), "/")
		forms := []string{bare}
		if windows && drivePrefix.MatchString(bare) && strings.HasPrefix(bare[2:], "/") {
			forms = append(forms, "/"+bare[:1]+bare[2:])
		}
		for _, form := range forms {
			if form == "" {
				continue
			}
			for at := 0; at < len(command); {
				i := strings.Index(command[at:], form)
				if i < 0 {
					break
				}
				start := at + i
				end := start + len(form)
				left, _ := utf8.DecodeLastRuneInString(command[:start])
				right, _ := utf8.DecodeRuneInString(command[end:])
				if (start == 0 || unicode.IsSpace(left) || strings.ContainsRune(pathBefore, left)) && (end == len(command) || unicode.IsSpace(right) || strings.ContainsRune(pathAfter, right)) {
					return spelling
				}
				at = start + 1
			}
		}
	}
	return ""
}

var (
	absoluteDirectory = regexp.MustCompile(`(?:^|[\s` + regexp.QuoteMeta(pathBefore) + `])((?:[A-Za-z]:)?[/\\][^\s` + regexp.QuoteMeta(pathBefore+"$*?[]{}") + `]*)`)
	campaignID        = regexp.MustCompile(`^[1-9]\d*-[0-9a-f]{6}$`)
)

func outsideDirs(command string) []string {
	var found []string
	for _, match := range absoluteDirectory.FindAllStringSubmatch(command, -1) {
		name := strings.TrimRight(match[1], "/\\")
		if name != "" && !slices.Contains(found, name) {
			if st, err := os.Stat(name); err == nil && st.IsDir() {
				found = append(found, name)
			}
		}
	}
	return found
}

// Match the shared owner record used by the maintainer's mutation campaign.
// Every child is named before it can observe the worktree (ADR-076).
type treeOwner struct {
	Parent int    `json:"parent"`
	Root   string `json:"root"`
	Child  int    `json:"child,omitempty"`
	Groups []int  `json:"groups,omitempty"`
	PIDs   []int  `json:"pids,omitempty"`
}

func (o treeOwner) live() bool {
	pidAlive := func(pid int) bool { return pid > 0 && pidState(pid) != dead }
	groupAlive := func(id int) bool { return runtime.GOOS != "windows" && id > 0 && pidState(-id) != dead }
	return pidAlive(o.Parent) || pidAlive(o.Child) || groupAlive(o.Child) || slices.ContainsFunc(o.Groups, groupAlive) || slices.ContainsFunc(o.PIDs, pidAlive)
}

type placement struct {
	id, dir, root string
	targets       []string
	owner         treeOwner
	ended         bool
	overlaid      int
}

func (p *placement) writeOwner() error {
	body, err := json.Marshal(p.owner)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(p.id, "owner.json"), body, 0600)
}
func (p *placement) own(pid int) error {
	if runtime.GOOS == "windows" {
		p.owner.PIDs = append(p.owner.PIDs, pid)
	} else {
		p.owner.Groups = append(p.owner.Groups, pid)
	}
	if err := p.writeOwner(); err != nil {
		return fmt.Errorf("the fence could not be recorded in the worktree's owner file (%w), so it was not run: a sweep could remove the tree under it", err)
	}
	return nil
}

func treeGit(root string, args ...string) (string, error) {
	argv := append([]string{"-C", root, "-c", "user.name=worktree", "-c", "user.email=worktree@localhost"}, args...)
	p := hooks.RunBounded(hooks.Process{Name: "git", Args: argv, Timeout: 120 * time.Second})
	if p.Err != nil {
		return "", p.Err
	}
	if p.Code == 0 && !p.Left {
		return p.Stdout, nil
	}
	if p.Code == 1 && args[0] == "stash" && strings.TrimSpace(p.Stdout+p.Stderr) == "" && !p.Left {
		return "", nil
	}
	reason := strings.TrimSpace(p.Stderr)
	if reason == "" {
		reason = fmt.Sprintf("exit %d", p.Code)
	}
	return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), reason)
}

func removeTree(root, id string) error {
	tree := filepath.Join(id, "tree")
	if st, err := os.Lstat(tree); err == nil {
		if linkLike(st) || !st.IsDir() {
			return fmt.Errorf("unrecognized worktree path %s", tree)
		}
		if _, err := treeGit(root, "worktree", "remove", "--force", tree); err != nil {
			if _, errStat := os.Lstat(filepath.Join(tree, ".git")); !os.IsNotExist(errStat) {
				return err
			}
		}
	}
	return os.RemoveAll(id)
}
func (p *placement) dispose(errOut io.Writer) {
	if p.id == "" {
		return
	}
	if !p.ended {
		fmt.Fprintf(errOut, "[adr-verify] the worktree %s is left for a later sweep: a fence in it was not confirmed ended.\n", p.id)
		return
	}
	if err := removeTree(p.root, p.id); err != nil {
		fmt.Fprintf(errOut, "[adr-verify] could not remove the worktree %s (%v); a later isolated run sweeps it.\n", p.id, err)
	}
}

func sweepTrees(root, home string) []string {
	var swept []string
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if !campaignID.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.IsDir() || linkLike(info) {
			continue
		}
		id := filepath.Join(home, entry.Name())
		raw, err := readFile(filepath.Join(id, "owner.json"))
		var stored treeOwner
		if err == nil && json.Unmarshal(raw, &stored) == nil && stored.Parent > 0 {
			if stored.live() {
				continue
			}
		} else {
			grace := 24 * time.Hour
			if os.IsNotExist(err) {
				grace = time.Minute
			}
			if time.Since(info.ModTime()) < grace {
				continue
			}
		}
		if removeTree(root, id) == nil {
			swept = append(swept, "removed a campaign worktree left by an earlier run: "+entry.Name())
		}
	}
	return swept
}

// Git normalizes tracked content on checkout. Restore the exact working-tree
// bytes, including CRLF, and carry untracked, non-ignored files with them.
func (p *placement) overlay(exclude map[string]bool) error {
	root, tree := p.root, p.dir
	dst, err := os.OpenRoot(tree)
	if err != nil {
		return err
	}
	defer dst.Close()
	for _, tracked := range []bool{false, true} {
		args := []string{"ls-files", "--others", "--exclude-standard", "-z"}
		if tracked {
			args = []string{"ls-files", "-s", "-z"}
		}
		listing, err := treeGit(root, args...)
		if err != nil {
			return err
		}
		for _, entry := range strings.Split(listing, "\x00") {
			if entry == "" {
				continue
			}
			name := entry
			if tracked {
				if !strings.HasPrefix(entry, "100") {
					continue
				}
				_, name, _ = strings.Cut(entry, "\t")
			}
			name = filepath.FromSlash(name)
			if !filepath.IsLocal(name) {
				return fmt.Errorf("file outside worktree: %s", name)
			}
			if !tracked && exclude[name] {
				continue
			}
			src := filepath.Join(root, name)
			info, err := os.Lstat(src)
			if tracked && os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if linkLike(info) {
				if tracked {
					continue
				}
				link, err := os.Readlink(src)
				if err != nil {
					return err
				}
				if err := dst.MkdirAll(filepath.Dir(name), 0755); err != nil {
					return err
				}
				if err := dst.Symlink(link, name); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("not a regular file: %s", name)
			}
			raw, err := readFile(src)
			if err != nil {
				return err
			}
			if st, err := dst.Lstat(name); err == nil {
				if !st.Mode().IsRegular() || !singleLink(filepath.Join(tree, name), st) {
					return fmt.Errorf("unsafe worktree overlay: %s", name)
				}
				if there, err := dst.ReadFile(name); err == nil && bytes.Equal(raw, there) {
					continue
				}
			}
			if err := dst.MkdirAll(filepath.Dir(name), 0755); err != nil {
				return err
			}
			if err := dst.WriteFile(name, raw, info.Mode().Perm()); err != nil {
				return err
			}
			if tracked {
				p.overlaid++
			}
		}
	}
	return nil
}

func buildTree(root, home string, owner int, exclude map[string]bool) (*placement, error) {
	var nonce [3]byte
	rand.Read(nonce[:])
	id := filepath.Join(home, fmt.Sprintf("%d-%x", owner, nonce))
	if err := os.Mkdir(id, 0700); err != nil {
		return nil, err
	}
	p := &placement{id: id, dir: filepath.Join(id, "tree"), root: root, owner: treeOwner{Parent: owner, Root: root}, ended: true}
	built := false
	defer func() {
		if !built {
			_ = removeTree(root, id)
		}
	}()
	if err := p.writeOwner(); err != nil {
		return nil, err
	}
	stash, err := treeGit(root, "stash", "create")
	if err != nil {
		return nil, err
	}
	commit := strings.TrimSpace(stash)
	if commit == "" {
		head, err := treeGit(root, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return nil, err
		}
		commit = strings.TrimSpace(head)
	}
	if _, err := treeGit(root, "worktree", "add", "--detach", p.dir, commit); err != nil {
		return nil, err
	}
	if err := p.overlay(exclude); err != nil {
		return nil, fmt.Errorf("the worktree could not be prepared (%w)", err)
	}
	built = true
	return p, nil
}

func (v *run) place(edits []edit) (*placement, []string) {
	checkout := &placement{dir: v.cwd, ended: true}
	for _, e := range edits {
		checkout.targets = append(checkout.targets, e.path)
	}
	var swept []string
	fallback := func(reason string) (*placement, []string) {
		fmt.Fprintf(v.out, "[adr-verify] in place: %s.\n", reason)
		return checkout, swept
	}
	if v.opts.has("--in-place") {
		return fallback("--in-place was given")
	}
	given := gitSays(v.cwd, "rev-parse", "--show-toplevel")
	if given == "" {
		return fallback(v.cwd + " is not inside a git checkout, so no worktree can be built")
	}
	root := resolved(given)
	if named := namesCheckout(v.cmd, []string{root, given}, runtime.GOOS == "windows"); named != "" {
		return fallback("the fence names this checkout's path " + named + ", which a worktree cannot redirect")
	}
	dir, err := filepath.Rel(root, v.cwd)
	if err != nil || !filepath.IsLocal(dir) {
		return fallback("the declared cwd is outside the checkout " + root)
	}
	home, err := campaignHome(root, true)
	if err != nil {
		return fallback(fmt.Sprintf("no worktree could be built (%v)", err))
	}
	swept = sweepTrees(root, home)
	p, err := buildTree(root, home, os.Getpid(), nil)
	if err != nil {
		return fallback(fmt.Sprintf("no worktree could be built (%v)", err))
	}
	p.dir = filepath.Join(p.id, "tree", dir)
	var unheld []string
	for _, e := range edits {
		rel, _ := filepath.Rel(v.cwd, e.path)
		path, err := inspect(p.dir, rel)
		if err != nil {
			unheld = append(unheld, e.rel)
			continue
		}
		if data, err := readFile(path); err != nil || !bytes.Equal(data, e.original) {
			unheld = append(unheld, e.rel)
		}
		p.targets = append(p.targets, path)
	}
	if len(unheld) > 0 {
		p.dispose(v.errOut)
		return fallback("the worktree does not hold " + strings.Join(unheld, ", ") + " as this checkout does (an ignored file is not carried into one)")
	}
	fmt.Fprintf(v.out, "[adr-verify] isolated in %s: both fences and the mutant run in a worktree of this checkout, at %s; the checkout is not touched.\n", filepath.Base(p.id), p.dir)
	return p, swept
}
