package mcp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"adrlint/corpus"
	"adrlint/next"
	"adrlint/recordfs"
	"github.com/D3-lt/quality-harness/core/hooks"
)

type invocation struct {
	gate, dir   string
	args, paths []string
	compactNext bool
}

func shown(path string) string {
	return recordfs.HomeShown(recordfs.HomeShownIn{Env: corpus.Real{}, Path: path}).Text
}

func existing(value string, directory bool) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", errors.New("no path was named")
	}
	if value == "~" || strings.HasPrefix(value, "~/") || os.PathSeparator == '\\' && strings.HasPrefix(value, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		value = filepath.Join(home, value[1:])
	}
	path, err := filepath.Abs(value)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("no such path %s", shown(path))
	}
	if directory && !info.IsDir() {
		return "", fmt.Errorf("expected a directory, got %s", shown(path))
	}
	return path, nil
}

func repository(path string) (string, error) {
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
			return root, nil
		}
		if st, err := os.Stat(filepath.Join(root, "docs", "adr")); err == nil && st.IsDir() {
			return root, nil
		}
		up := filepath.Dir(root)
		if root == up {
			return "", fmt.Errorf("no repository root (.git or docs/adr) above %s", shown(path))
		}
		root = up
	}
}

// Only these exact read operations can cross the protocol boundary. Paths
// become absolute before they reach a flag parser. No client-supplied argv,
// executable or shell text is forwarded.
func prepare(name string, args object) (invocation, error) {
	var c invocation
	arg := func(k string) string { v, _ := args[k].(string); return v }
	paths := func(keys ...string) error {
		for _, key := range keys {
			values, isList := args[key].([]any)
			if !isList {
				values = []any{arg(key)}
			}
			if len(values) == 0 {
				return errors.New("no path was named")
			}
			for _, v := range values {
				p, err := existing(v.(string), false)
				if err != nil {
					return err
				}
				c.paths = append(c.paths, p)
				c.args = append(c.args, p)
			}
		}
		return nil
	}
	var err error
	switch name {
	case "qh_adr_lint":
		c.gate = "adr-lint"
		err = paths("adr")
		if err == nil && arg("tasks_dir") != "" {
			err = paths("tasks_dir")
		}
	case "qh_adr_next":
		c.gate = "adr-next"
		_, hasTask := args["task"]
		brief := args["brief"] == true
		c.compactNext = brief || hasTask
		if brief && hasTask || c.compactNext && args["all"] == true {
			return c, errors.New("qh_adr_next accepts only one of 'brief', 'task' or 'all'")
		}
		if hasTask && !next.ValidTaskRef(arg("task")) {
			return c, errors.New("qh_adr_next needs a task reference such as ADR-112/T1")
		}
		p, err := existing(arg("path"), c.compactNext)
		if err != nil {
			return c, err
		}
		c.paths = []string{p}
		c.args = []string{p}
		if hasTask {
			c.args = append(c.args, "--task", arg("task"))
		}
		for _, key := range []string{"brief", "all", "json"} {
			if args[key] == true {
				c.args = append(c.args, "--"+key)
			}
		}
	case "qh_adr_debt":
		c.gate = "adr-debt"
		err = paths("dirs")
	case "qh_adr_judge":
		c.gate = "adr-judge"
		if args["rubric"] == true {
			c.args = []string{"--rubric"}
		} else if arg("adr") == "" {
			err = errors.New("qh_adr_judge needs either 'adr' or 'rubric'")
		} else {
			err = paths("adr")
		}
	case "qh_arch_lint":
		c.gate = "arch-lint"
		err = paths("doc")
	case "qh_adr_retire_check":
		c.gate = "adr-retire-check"
		readme, active, archive := arg("archive_readme"), arg("active_root"), arg("archive_root")
		switch {
		case readme != "" && (active != "" || archive != ""):
			err = errors.New("qh_adr_retire_check takes either 'archive_readme' or the pair 'active_root'/'archive_root', never both")
		case readme != "":
			err = paths("archive_readme")
		case active == "" && archive == "":
			err = errors.New("qh_adr_retire_check needs 'archive_readme', or both 'active_root' and 'archive_root'")
		case active == "" || archive == "":
			err = errors.New("--adopt mode needs BOTH 'active_root' and 'archive_root'")
		default:
			c.args = []string{"--adopt"}
			err = paths("active_root", "archive_root")
		}
	case "qh_postmortem_verify":
		c.gate = "postmortem-verify"
		err = paths("files")
	case "qh_adr_context":
		c.gate = "adr-context"
		if args["json"] == true {
			c.args = []string{"--json"}
		}
		if err = paths("paths"); err == nil {
			if arg("root") != "" {
				c.dir, err = existing(arg("root"), true)
			} else {
				c.dir, err = repository(c.paths[0])
			}
		}
	case "qh_orientation":
		c.gate = "orientation"
		if err = paths("directory"); err == nil {
			c.dir = c.paths[0]
		}
	case "qh_adr_show", "qh_adr_state", "qh_adr_index_status", "qh_adr_graph_conflicts", "qh_adr_graph_candidates":
		c.gate = "adr"
		c.dir, err = existing(arg("repo"), true)
		c.paths = []string{c.dir}
		node := arg("node")
		if strings.HasPrefix(node, "-") {
			return c, fmt.Errorf("'%s' is not a node (ADR-N, ADR-N/Tn or agent:<name>)", node)
		}
		switch name {
		case "qh_adr_show":
			c.args = []string{"show", node}
		case "qh_adr_state":
			c.args = []string{"state", "show"}
			if node != "" {
				c.args = append(c.args, node)
			}
		case "qh_adr_index_status":
			c.args = []string{"index"}
		case "qh_adr_graph_conflicts":
			c.args = []string{"graph", "conflicts"}
		case "qh_adr_graph_candidates":
			c.args = []string{"graph", "candidates"}
		}
	default:
		err = errors.New("unknown reading tool")
	}
	return c, err
}

// A normal CLI can cache a corpus scan and collect a caller's diagnostics.
// Neither is a read. Set the child environment before process observation
// starts so that the launch itself also leaves no trace file.
func readEnvironment() []string {
	env := []string{"QH_ADR_LINT_INDEX=off", "GIT_OPTIONAL_LOCKS=0"}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, "QH_ADR_LINT_INDEX") || strings.HasPrefix(key, "QUALITY_HARNESS_TRACE_") ||
			strings.HasPrefix(key, "GIT_TRACE") || key == "GIT_OPTIONAL_LOCKS" || key == "ADR_LINT_TRACE" || key == "ADR_LINT_CPUPROFILE" {
			continue
		}
		env = append(env, entry)
	}
	return env
}

func execute(c invocation) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	command := c.gate
	if command == "adr-lint" {
		command = "mcp-lint"
	}
	result := hooks.RunBounded(hooks.Process{Name: exe, Args: append([]string{command}, c.args...), Dir: c.dir, Env: readEnvironment(), Timeout: 120 * time.Second})
	if result.TimedOut {
		return "", fmt.Errorf("%s did not finish within 120s", c.gate)
	}
	if result.Err != nil {
		return "", fmt.Errorf("%s did not run (%w)", c.gate, result.Err)
	}
	if !result.Ended || result.Left {
		return "", fmt.Errorf("%s did not confirm a clean exit", c.gate)
	}
	if result.Code < 0 {
		return "", fmt.Errorf("%s was interrupted (%s)", c.gate, result.Signal)
	}
	return report(c, result.Code, result.Stdout, result.Stderr)
}

func report(c invocation, code int, stdout, stderr string) (string, error) {
	// Compact adr-next uses exit 1 for an unavailable or ambiguous answer.
	if code == 2 || c.compactNext && code == 1 {
		why := strings.TrimSpace(stderr)
		if why == "" {
			why = strings.TrimSpace(stdout)
		}
		if why == "" {
			why = "it said nothing"
		}
		first, _, _ := strings.Cut(why, "\n")
		return "", fmt.Errorf("%s exit %d — %s", c.gate, code, strings.TrimSuffix(first, "\r"))
	}
	read := strings.Join(c.paths, ", ")
	if read == "" {
		read = "—"
	}
	// Keep the legacy result labels for clients matching the gate header.
	label := c.gate
	if label == "adr-context" || label == "orientation" {
		label += ".mjs"
	}
	text := fmt.Sprintf("%s exit %d\nread: %s\n\n%s", label, code, read, stdout)
	if stderr != "" {
		text += "\n\n" + stderr
	}
	return strings.ReplaceAll(text, "\r\n", "\n"), nil
}
