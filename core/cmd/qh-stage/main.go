// qh-stage selects the same runtime files for a local build and a release.
// It never executes a file from the input tar or extracts it to the checkout.
package main

import (
	"archive/tar"
	_ "embed"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/D3-lt/quality-harness/core/internal/plugin"
)

//go:embed THIRD_PARTY_NOTICES.txt
var notices []byte

type entry struct {
	data []byte
	mode fs.FileMode
}

type tree map[string]entry

// The locked reviewer contract exercises the original command in the source
// templates. Both the local and release installers bind it to the Go launcher.
var reviewerCommand = strings.NewReplacer(
	`node "${CLAUDE_PLUGIN_ROOT}/scripts/host-review.mjs"`, `"${CLAUDE_PLUGIN_ROOT}/bin/qh" host-review`,
	`node ${CLAUDE_PLUGIN_ROOT}/scripts/host-review.mjs`, `"${CLAUDE_PLUGIN_ROOT}/bin/qh" host-review`,
	"host-review.mjs", "qh host-review",
)

func (t tree) add(name string, mode fs.FileMode, read func() ([]byte, error)) error {
	if !mode.IsRegular() || !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
		return fmt.Errorf("unsupported plugin source entry: %s", name)
	}
	// Both Git inputs are repository-relative. Only these two documents
	// may come from outside the plugin, and the plugin cannot replace them.
	name, fromPlugin := strings.CutPrefix(name, "plugin/")
	if !fromPlugin {
		if name != "LICENSE" && name != "NOTICE" {
			return fmt.Errorf("unsupported repository entry: %s", name)
		}
		mode = 0644
	}
	// The historical gates and modules remain runnable by the maintainer
	// suites. No implementation or interpreter shim from those trees ships.
	dir, _, _ := strings.Cut(name, "/")
	if name == "skills/mutation-audit/observer_check.py" {
		return nil
	}
	switch dir {
	case "bin", "lib":
		return nil
	case "scripts":
		switch name {
		case "scripts/qh-hook.sh":
			mode = 0755
		default:
			return nil
		}
	case "agents", "evals", "hooks", "skills", "templates", "workflows":
		switch path.Ext(name) {
		case ".md", ".yaml", ".json":
		case ".js":
			if dir != "workflows" {
				return fmt.Errorf("unsupported plugin source entry: %s", name)
			}
		default:
			return fmt.Errorf("unsupported plugin source entry: %s", name)
		}
	default:
		if fromPlugin && name != ".claude-plugin/plugin.json" && name != "README.md" {
			return fmt.Errorf("unsupported plugin source entry: %s", name)
		}
	}
	if _, ok := t[name]; ok {
		return fmt.Errorf("duplicate plugin source entry: %s", name)
	}
	body, err := read()
	if err != nil {
		return err
	}
	if dir == "skills" || dir == "workflows" {
		body = []byte(reviewerCommand.Replace(string(body)))
	}
	t[name] = entry{body, mode.Perm()}
	return nil
}

const launcher = `#!/bin/sh
set -eu
script=$0
case "$script" in *\\*) script=$(printf '%s' "$script" | tr '\\' '/') ;; esac
case "$script" in */*) directory=${script%/*} ;; *) directory=. ;; esac
`

func (t tree) launchers() error {
	// Never create a partially runnable plugin from a damaged source tree.
	for _, required := range []string{"LICENSE", "NOTICE", ".claude-plugin/plugin.json", "scripts/qh-hook.sh", "hooks/hooks.json"} {
		if len(t[required].data) == 0 {
			return fmt.Errorf("missing required plugin file: %s", required)
		}
	}
	t["THIRD_PARTY_NOTICES.txt"] = entry{notices, 0644}
	for _, name := range []string{"post-edit-check", "facts-gate-dispatch", "pre-merge-gate"} {
		script := launcher + `exec sh "$directory/qh-hook.sh" ` + name + " \"$@\"\n"
		t["scripts/"+name+".sh"] = entry{[]byte(script), 0755}
	}
	for _, name := range append([]string{"qh", "adr"}, plugin.Gates...) {
		command := name + " "
		if name == "qh" {
			command = ""
		}
		script := launcher + `exec sh "$directory/../scripts/qh-hook.sh" ` + command + "\"$@\"\n"
		t["bin/"+name] = entry{[]byte(script), 0755}
		// cmd.exe must forward the arguments and exit status once. The checksum
		// probe gets neither command arguments nor the MCP client's stdin.
		cmd := `@echo off
setlocal DisableDelayedExpansion
for %%I in ("%~dp0..") do set "CLAUDE_PLUGIN_ROOT=%%~fI"
set "QH_NATIVE=%CLAUDE_PLUGIN_ROOT%\native\qh-windows-amd64.exe"
"%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop'; $p=$env:QH_NATIVE; $sha=[IO.File]::ReadAllText($p+'.sha256').Trim(); if ($sha -notmatch '^[0-9a-f]{64}$' -or (Get-FileHash -LiteralPath $p -Algorithm SHA256).Hash -ne $sha) { exit 1 }" <NUL
if errorlevel 1 goto :invalid
"%QH_NATIVE%" ` + command + `%*
exit /b %errorlevel%
:invalid
echo quality-harness: could not run: the bundled Go core is missing or its checksum differs; reinstall the plugin 1>&2
exit /b 1
`
		t["bin/"+name+".cmd"] = entry{[]byte(strings.ReplaceAll(cmd, "\n", "\r\n")), 0644}
	}
	return nil
}

func stageArchive(input io.Reader, output io.Writer) error {
	files := tree{}
	reader := tar.NewReader(input)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir {
			continue
		}
		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported plugin source entry: %s", header.Name)
		}
		if err := files.add(header.Name, header.FileInfo().Mode(), func() ([]byte, error) { return io.ReadAll(reader) }); err != nil {
			return err
		}
	}
	if err := files.launchers(); err != nil {
		return err
	}
	files, _, err := files.profile("")
	if err != nil {
		return err
	}
	writer := tar.NewWriter(output)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f := files[name]
		if err := writer.WriteHeader(&tar.Header{Name: name, Mode: int64(f.mode), Size: int64(len(f.data)), Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		if _, err := writer.Write(f.data); err != nil {
			return err
		}
	}
	return writer.Close()
}

func run(args []string) error {
	switch {
	case len(args) == 3 && args[0] == "archive":
		in, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(args[2], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = stageArchive(in, out)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(args[2])
		}
		return err
	case len(args) == 2 && args[0] == "install" && args[1] != "" && !strings.HasPrefix(args[1], "-"):
		return install(args[1], "")
	case len(args) == 3 && args[0] == "install" && (args[1] == "--core" || args[1] == "--full") && args[2] != "" && !strings.HasPrefix(args[2], "-"):
		return install(args[2], args[1])
	default:
		return fmt.Errorf("usage: qh-stage install [--core|--full] <new directory> | archive <git.tar> <runtime.tar>")
	}
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "qh-stage:", err)
		os.Exit(1)
	}
}
