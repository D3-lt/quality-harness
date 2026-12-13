// Package gates implements the standalone record checks shipped with qh.
package gates

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"adrlint/corpus"
	"adrlint/grammar"
	"adrlint/recordfs"
	"adrlint/textx"
)

type gate struct {
	name        string
	out, stderr io.Writer
	ci          bool
}

// Main runs the named gate. The qh dispatcher handles --version and sets the plugin root.
func Main(name string, args []string) int { return run(name, args, os.Stdout, os.Stderr) }

type ciStatus int

const (
	ciFinding     ciStatus = 1
	ciUsage       ciStatus = 2
	ciNoWork      ciStatus = 3
	ciCouldNotRun ciStatus = 4
)

// CI uses the same checks and streams as Main. The legacy codes overlap, so
// select the status where the gate still knows what it observed.
func CI(name string, args []string) int {
	return gate{name: name, out: os.Stdout, stderr: os.Stderr, ci: true}.dispatch(args)
}

func (g gate) exit(legacy int, status ciStatus) int {
	if g.ci {
		return int(status)
	}
	return legacy
}

func run(name string, args []string, out, stderr io.Writer) int {
	return gate{name: name, out: out, stderr: stderr}.dispatch(args)
}

func (g gate) dispatch(args []string) int {
	name, out, stderr := g.name, g.out, g.stderr
	if g.ci && slices.Contains(args, "") {
		fmt.Fprintln(stderr, name+": empty argument")
		return int(ciUsage)
	}
	if name == "spec-verify" {
		return g.spec(args)
	}
	if !g.ci && (slices.Contains(args, "--help") || slices.Contains(args, "-h")) {
		fmt.Fprintln(out, usage[name])
		return 0
	}
	if !g.ci && name == "adr-judge" && slices.Contains(args, "--rubric") {
		fmt.Fprint(out, rubric+"\n")
		return 0
	}
	for i, a := range args {
		if name == "adr-retire-check" && a == "--adopt" && (!g.ci || i == 0 && len(args) == 3) {
			continue
		}
		if strings.HasPrefix(a, "--") || g.ci && strings.HasPrefix(a, "-") {
			fmt.Fprintln(stderr, "unknown option:", a)
			if name == "adr-judge" {
				fmt.Fprintln(stderr, "\n"+usage[name])
				return 2
			}
			return g.exit(1, ciUsage)
		}
	}
	switch name {
	case "adr-judge":
		if len(args) == 0 || g.ci && len(args) != 1 {
			fmt.Fprintln(stderr, usage[name])
			return 2
		}
		return g.judge(pyPath(args[0]))
	case "adr-debt":
		if len(args) > 0 {
			return g.debt(args)
		}
	case "adr-retire-check":
		if len(args) == 1 || (len(args) == 3 && args[0] == "--adopt") {
			return g.retire(args)
		}
	case "arch-lint":
		if len(args) == 1 {
			return g.arch(pyPath(args[0]))
		}
	case "postmortem-verify":
		if len(args) > 0 {
			return g.postmortems(args)
		}
	default:
		fmt.Fprintln(stderr, "unknown gate:", name)
		return 2
	}
	fmt.Fprintln(out, usage[name])
	return g.exit(1, ciUsage)
}

func (g gate) identity() string {
	exe, _ := os.Executable()
	return recordfs.GateIdentity(recordfs.GateIdentityIn{Env: corpus.Real{}, Tool: g.name, Exe: exe}).Text
}

func (g gate) cannotRun(path string, err error) int {
	fmt.Fprintf(g.stderr, "[%s] could not run: %s — %s\n", g.name, shown(path), reason(err))
	return g.exit(2, ciCouldNotRun)
}

// An absent heading is advice. Contradictions and unsupported claims block.
type findings struct{ failures, advice []string }

func (f *findings) fail(message string)   { f.failures = append(f.failures, message) }
func (f *findings) advise(message string) { f.advice = append(f.advice, message) }

func (g gate) report(label string, f findings) int {
	status, code := "PASS", 0
	if len(f.failures) > 0 {
		status, code = "FAIL", 1
	}
	fmt.Fprintf(g.out, "[%s] %s · %s\n", status, label, g.identity())
	for _, msg := range f.failures {
		fmt.Fprintln(g.out, "  "+msg)
	}
	for _, msg := range f.advice {
		fmt.Fprintln(g.out, "  advice: "+msg)
	}
	return code
}

func shown(path string) string {
	return recordfs.HomeShown(recordfs.HomeShownIn{Env: corpus.Real{}, Path: path}).Text
}

func reason(err error) string {
	if runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(32)) {
		return "held open by another process (a Windows sharing violation)"
	}
	return recordfs.OSReason(recordfs.OSReasonIn{Err: err}).Text
}

func readBytes(path string) ([]byte, error) {
	// corpus.Real refuses to open devices and FIFOs, including symlinks to them.
	file, err := corpus.Real{}.ReadFile(corpus.ReadFileIn{Path: path})
	return file.Data, err
}

func universalLines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func readText(path string) (string, error) {
	b, err := readBytes(path)
	return universalLines(corpus.DecodeReplace(b)), err
}

func readRegular(path string) (string, error) {
	if isDir(path) {
		return "", corpus.ErrNotRegular
	}
	return readText(path)
}

func pyPath(path string) string    { return recordfs.PyPath(recordfs.PathIn{Path: path}).Path }
func join(dir, path string) string { return recordfs.PyJoin(recordfs.JoinIn{A: dir, B: path}).Path }
func resolved(path string) string {
	r, err := corpus.Real{}.Resolve(corpus.ResolveIn{Path: path})
	if err != nil {
		return filepath.Clean(path)
	}
	return r.Path
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }
func isDir(path string) bool  { s, err := os.Stat(path); return err == nil && s.IsDir() }
func isFile(path string) bool { s, err := os.Stat(path); return err == nil && s.Mode().IsRegular() }
func strip(s string) string   { return strings.TrimFunc(s, textx.IsSpace) }
func clipped(s string, width int) string {
	return textx.Clipped(textx.ClippedIn{Text: s, Width: width}).Text
}
func splitlines(s string) []string { return textx.Splitlines(textx.SplitlinesIn{Text: s}).Lines }

func sections(text string) map[string][]string {
	m := make(map[string][]string)
	for _, s := range grammar.SectionsOf(grammar.SectionsOfIn{Text: text}).Sections {
		m[s.Heading] = s.Lines
	}
	return m
}

const (
	sp       = "[" + textx.SpaceClass + "]"
	nonSpace = "[^" + textx.SpaceClass + "]"
	tick     = "`"
	fence    = "```"
)

var digit = "[" + textx.DigitClass + "]"
