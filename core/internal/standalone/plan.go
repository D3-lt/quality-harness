package standalone

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

type snapshot struct {
	info       fs.FileInfo
	hash, link string
}

type entry struct {
	source, relative, target string
	contents                 string
	mode                     fs.FileMode
	before                   snapshot
	state, why               string
}

func inspect(file string) (snapshot, error) {
	info, err := os.Lstat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return snapshot{}, nil
	}
	if err != nil {
		return snapshot{}, err
	}
	s := snapshot{info: info}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		s.link, err = os.Readlink(file)
	case info.Mode().IsRegular():
		s.hash = digest(file)
		if s.hash == "" {
			err = errors.New("file could not be read")
		}
	case info.IsDir():
		err = errors.New("a directory where a file belongs")
	default:
		err = errors.New("not a regular file")
	}
	return s, err
}

func (before snapshot) matches(now snapshot) bool {
	if before.info == nil || now.info == nil {
		return before.info == nil && now.info == nil
	}
	return os.SameFile(before.info, now.info) && before.link == now.link && before.hash == now.hash && before.info.Mode() == now.info.Mode()
}

func within(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && filepath.IsLocal(rel)
}

// A marker is permission to refresh only the launcher's own header. A user
// script quoting a diagnostic about forwarders is not itself a forwarder.
func marked(body, mark string) bool {
	lines := strings.SplitN(body, "\n", 3)
	if len(lines) < 2 {
		return false
	}
	first := strings.TrimSuffix(lines[0], "\r")
	second := strings.TrimSuffix(lines[1], "\r")
	ours := func(prefix string) bool { return second == prefix+mark || strings.HasPrefix(second, prefix+mark+":") }
	return first == "#!/bin/sh" && ours("# ") || strings.EqualFold(first, "@echo off") && ours("rem ")
}

func (in install) replaceable(e entry, old string) (bool, string) {
	if e.before.info == nil {
		return true, "absent"
	}
	if target := e.before.link; target != "" {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(e.target), target)
		}
		if within(in.cache(), target) || target == e.source {
			return true, "our link"
		}
		return false, "a symlink to something outside this plugin"
	}
	if marked(old, forwarderMark) || marked(old, pinnedMark) {
		return true, "our forwarder"
	}
	if hash := digest(e.source); hash != "" && e.before.hash == hash {
		return true, "a copy of a released file"
	}
	shipped, err := filepath.Rel(in.root, e.source)
	if err == nil && filepath.IsLocal(shipped) {
		for _, version := range in.versions() {
			if e.before.hash == digest(filepath.Join(in.cache(), version, shipped)) {
				return true, "a copy of a released file"
			}
		}
	}
	if lineage(old, preamble(e.source), filepath.ToSlash(e.relative)) {
		return true, "a drifted copy of this same file"
	}
	return false, "not a file this plugin installed — it may be your own"
}

func (in install) prepare(e entry, link bool, gate string) entry {
	before, err := inspect(e.target)
	if err != nil {
		reason := err.Error()
		if errors.Is(err, syscall.ELOOP) {
			reason = "ELOOP"
		}
		e.state, e.why = "skipped", "could not look at it ("+reason+")"
		return e
	}
	e.before = before
	var old string
	if before.info != nil && before.link == "" {
		if gate != "" {
			old = preamble(e.target)
		} else {
			old = readText(e.target)
		}
	}
	if gate != "" {
		windows := strings.HasSuffix(e.relative, ".cmd")
		// Copy mode may upgrade a legacy forwarder but never turns one back
		// into a version-pinned copy.
		if link || marked(old, forwarderMark) {
			e.contents = in.forwarder(gate, windows)
		} else {
			e.contents = in.pinned(gate, windows)
		}
	}
	if before.info != nil && before.link == "" && before.info.Size() == int64(len(e.contents)) && old == e.contents &&
		(runtime.GOOS == "windows" || e.mode&0100 == 0 || before.info.Mode()&0100 != 0) {
		e.state = "current"
		return e
	}
	if ok, why := in.replaceable(e, old); !ok {
		e.state, e.why = "skipped", why
	} else if before.info == nil {
		e.state = "missing"
	} else if link {
		e.state = "replaced"
	} else {
		e.state = "drifted"
	}
	return e
}

func (in install) plan(link bool) []entry {
	var work []entry
	for _, gate := range gateNames(in.root) {
		for _, ext := range []string{"", ".cmd"} {
			rel := filepath.Join("bin", gate+ext)
			mode := fs.FileMode(0755)
			if ext != "" {
				mode = 0644
			}
			e := entry{relative: rel, target: in.claude(rel), source: filepath.Join(in.root, rel), mode: mode}
			if e = in.prepare(e, link, gate); e.state != "current" {
				work = append(work, e)
			}
		}
	}
	if link {
		return work
	}
	settings := in.settings()
	for _, s := range scopes {
		if s.home == "bin" {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(in.root, s.source))
		for _, f := range files {
			if s.wired && !strings.Contains(settings, f.Name()) {
				continue
			}
			rel := filepath.Join(s.home, f.Name(), s.leaf)
			source := filepath.Join(in.root, s.source, f.Name(), s.leaf)
			target := in.claude(rel)
			if !isFile(source) {
				continue
			}
			if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
				continue
			}
			e := entry{source: source, target: target, relative: rel, mode: 0644}
			if s.wired {
				e.contents = "#!/bin/sh\n# " + pinnedMark + "\nexec sh " + shellWord(filepath.ToSlash(source)) + " \"$@\"\n"
				e.mode = 0755
			} else {
				data, err := os.ReadFile(source)
				if err != nil {
					e.state, e.why = "skipped", "could not read the installed file"
					work = append(work, e)
					continue
				}
				e.contents = string(data)
			}
			if e = in.prepare(e, false, ""); e.state != "current" {
				work = append(work, e)
			}
		}
	}
	return work
}

// A symlinked parent can redirect a path outside the installation. Walk each
// component before creating the next one, including the backup destination.
func (in install) makeParent(file string) error {
	dir, err := filepath.Rel(in.home, filepath.Dir(file))
	if err != nil || !filepath.IsLocal(dir) {
		return fmt.Errorf("outside the home directory: %s", file)
	}
	here := in.home
	for part := range strings.SplitSeq(dir, string(filepath.Separator)) {
		here = filepath.Join(here, part)
		if err := os.Mkdir(here, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := os.Lstat(here)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is not a plain directory", here)
		}
	}
	return nil
}

// Preserve the original, including a symlink itself, before creating the new
// file. An exclusive create prevents clobbering another writer's replacement.
func (in install) write(e entry, backup string) (bool, error) {
	if e.state == "skipped" || e.state == "current" {
		return false, errors.New("entry was not selected for writing")
	}
	if err := in.makeParent(e.target); err != nil {
		return false, err
	}
	now, err := inspect(e.target)
	if err != nil {
		return false, err
	}
	if !e.before.matches(now) {
		return false, errors.New("the target changed since it was inspected")
	}
	saved := ""
	if now.info != nil {
		saved = filepath.Join(backup, e.relative)
		if err := in.makeParent(saved); err != nil {
			return false, err
		}
		if _, err := os.Lstat(saved); !errors.Is(err, fs.ErrNotExist) {
			return false, fmt.Errorf("could not reserve backup %s", saved)
		}
		if err := os.Rename(e.target, saved); err != nil {
			return false, fmt.Errorf("could not archive original, so it was not replaced: %w", err)
		}
	}
	f, err := os.OpenFile(e.target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		_, err = f.WriteString(e.contents)
		if err == nil {
			err = f.Chmod(e.mode)
		}
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			_ = os.Remove(e.target)
		}
	}
	if err != nil && saved != "" {
		if _, e2 := os.Lstat(e.target); errors.Is(e2, fs.ErrNotExist) && os.Rename(saved, e.target) == nil {
			return false, err
		}
		return true, fmt.Errorf("%w (original kept in %s)", err, saved)
	}
	return saved != "", err
}
