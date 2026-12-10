package corpus

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Real is the process: the only place in adr-lint that calls os and os/exec.
type Real struct{}

var _ Env = Real{}

func (Real) ReadFile(in ReadFileIn) (ReadFileOut, error) {
	// Never open what is neither a regular file nor a directory: opening a FIFO with no writer blocks
	// the reader until it is killed (record.py read_regular, ADR-092 Decision 10). A directory is left to
	// the read, which says "is a directory", as Python's does.
	if info, err := os.Stat(in.Path); err == nil && !info.Mode().IsRegular() && !info.IsDir() {
		return ReadFileOut{}, &os.PathError{Op: "read", Path: in.Path, Err: ErrNotRegular}
	}
	data, err := os.ReadFile(in.Path)
	return ReadFileOut{Data: data}, err
}

func (Real) Stat(in StatIn) (StatOut, error) {
	info, err := os.Stat(in.Path)
	if err != nil {
		return StatOut{}, err
	}
	return StatOut{Size: info.Size(), IsDir: info.IsDir(), IsRegular: info.Mode().IsRegular()}, nil
}

func (Real) ListDir(in ListDirIn) (ListDirOut, error) {
	items, err := os.ReadDir(in.Path)
	if err != nil {
		return ListDirOut{}, err
	}
	out := make([]Entry, 0, len(items))
	for _, item := range items {
		isDir := item.IsDir()
		if item.Type()&os.ModeSymlink != 0 { // Python's is_dir() follows links
			if info, err := os.Stat(filepath.Join(in.Path, item.Name())); err == nil {
				isDir = info.IsDir()
			}
		}
		out = append(out, Entry{Name: item.Name(), IsDir: isDir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return ListDirOut{Entries: out}, nil
}

func (Real) Git(in GitIn) (GitOut, error) {
	timeout := in.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	args := in.Args
	if in.Dir != "" {
		args = append([]string{"-C", in.Dir}, in.Args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	cmd.WaitDelay = time.Second
	if in.Stdin != "" {
		cmd.Stdin = strings.NewReader(in.Stdin)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	text := DecodeReplace(stdout.Bytes())
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return GitOut{}, fmt.Errorf("git %s: %w", strings.Join(in.Args, " "), ctx.Err())
	case err == nil:
		return GitOut{Stdout: text}, nil
	case errors.As(err, &exit):
		return GitOut{Stdout: text, Code: exit.ExitCode()}, nil
	default:
		return GitOut{}, err
	}
}

func (Real) Getenv(in GetenvIn) GetenvOut {
	value, set := os.LookupEnv(in.Name)
	return GetenvOut{Value: value, Set: set}
}

func (Real) Resolve(in ResolveIn) (ResolveOut, error) {
	abs, err := filepath.Abs(in.Path)
	if err != nil {
		return ResolveOut{}, err
	}
	// Resolve the longest existing prefix, keep the rest as written.
	rest := ""
	cur := abs
	for hops := 0; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return ResolveOut{Path: filepath.Join(real, rest)}, nil
		}
		// A dangling link is followed to where it points, as Python's realpath does.
		if target, err := os.Readlink(cur); err == nil && hops < 40 {
			hops++
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(cur), target)
			}
			cur = target
			continue
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ResolveOut{Path: abs}, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func (Real) MkdirAll(in MkdirAllIn) error { return os.MkdirAll(in.Path, 0o755) }

func (Real) AtomicWrite(in AtomicWriteIn) error {
	temp := filepath.Join(filepath.Dir(in.Path), fmt.Sprintf("%s.%d.tmp", filepath.Base(in.Path), os.Getpid()))
	err := os.WriteFile(temp, in.Data, 0o644)
	if err == nil {
		err = replaceFile(temp, in.Path)
	}
	if err != nil {
		_ = os.Remove(temp)
	}
	return err
}

func (Real) Write(in WriteIn) error {
	stream := os.Stdout
	if in.Stream == Stderr {
		stream = os.Stderr
	}
	_, err := stream.WriteString(in.Text)
	return err
}

func (Real) Now(NowIn) NowOut { return NowOut{Time: time.Now()} }
