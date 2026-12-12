package standalone

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/D3-lt/quality-harness/core/internal/plugin"
)

const (
	forwarderMark = "quality-harness-forwarder"
	pinnedMark    = "quality-harness-pinned"
)

func gateNames(root string) []string {
	var names []string
	for _, name := range append([]string{"qh", "adr"}, plugin.Gates...) {
		if isFile(filepath.Join(root, "bin", name)) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func shellWord(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
func batchPath(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "/", `\`), "%", "%%")
}

// The staged launchers locate the verified binary relative to their own
// installation. Copy mode therefore pins a reference to the complete bundle,
// never a launcher that would look for a missing ~/.claude/native directory.
func (in install) pinned(gate string, windows bool) string {
	if windows {
		return crlf("@echo off\nrem " + pinnedMark + "\nsetlocal DisableDelayedExpansion\n\"" + batchPath(in.root) + `\bin\` + gate + `.cmd" %*` + "\n")
	}
	return "#!/bin/sh\n# " + pinnedMark + "\nexec " + shellWord(filepath.ToSlash(filepath.Join(in.root, "bin", gate))) + " \"$@\"\n"
}

func crlf(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

// The shell only needs to find a bootstrap launcher. Go chooses the installed
// version from Claude's registry, falling back to numeric cache order. A
// session pin bypasses discovery, and the final invocation alone gets stdin.
func (in install) forwarder(gate string, windows bool) string {
	// A non-cache install can bootstrap the resolver from its own launcher.
	// Never put a versioned cache path in a forwarder.
	fallback := ""
	if rel, err := filepath.Rel(in.cache(), in.root); err != nil || !filepath.IsLocal(rel) {
		fallback = in.root
	}
	if windows {
		extra := ""
		if fallback != "" {
			extra = `if not defined QH_ROOT if exist "` + batchPath(fallback) + `\bin\qh.cmd" for /f "delims=" %%R in ('call "` + batchPath(fallback) + `\bin\qh.cmd" standalone-resolve --installed --fallback 2^>nul') do set "QH_ROOT=%%R"` + "\n"
		}
		script := `@echo off
rem quality-harness-forwarder: resolve the installed plugin at call time
setlocal DisableDelayedExpansion
set "QH_ROOT="
if defined QH_PLUGIN_ROOT if exist "%QH_PLUGIN_ROOT%\bin\qh.cmd" set "QH_ROOT=%QH_PLUGIN_ROOT%"
if not defined QH_ROOT if defined CLAUDE_PLUGIN_ROOT if exist "%CLAUDE_PLUGIN_ROOT%\bin\qh.cmd" set "QH_ROOT=%CLAUDE_PLUGIN_ROOT%"
if defined QH_ROOT goto :launch
set "QH_CACHE=%USERPROFILE%\.claude\plugins\cache\quality-harness\quality-harness"
for /d %%D in ("%QH_CACHE%\*.*.*") do if not defined QH_ROOT if exist "%%~fD\.claude-plugin\plugin.json" if exist "%%~fD\bin\qh.cmd" for /f "delims=" %%R in ('call "%%~fD\bin\qh.cmd" standalone-resolve --installed 2^>nul') do set "QH_ROOT=%%R"
` + extra + `:launch
if not defined QH_ROOT goto :missing
if not exist "%QH_ROOT%\bin\qh" goto :missing
if not exist "%QH_ROOT%\bin\qh.cmd" goto :missing
if not exist "%QH_ROOT%\bin\@GATE@.cmd" goto :missing
for %%G in ("%QH_ROOT%\bin\@GATE@.cmd") do if /i "%%~fG"=="%~f0" goto :missing
"%QH_ROOT%\bin\@GATE@.cmd" %*
:missing
echo quality-harness: no installed plugin could run this gate. Install or update the plugin, then re-run. 1>&2
exit /b 4
`
		// Chaining the target batch file, without CALL, avoids a second parse of
		// the user's arguments and preserves the command's exit code.
		return crlf(strings.ReplaceAll(script, "@GATE@", gate))
	}
	extra := ""
	if fallback != "" {
		extra = "if [ -z \"$root\" ]; then\n  root=$(" + shellWord(filepath.ToSlash(filepath.Join(fallback, "bin", "qh"))) + " standalone-resolve --installed --fallback --posix </dev/null 2>/dev/null) || root=\nfi\n"
	}
	script := `#!/bin/sh
# quality-harness-forwarder: resolve the installed plugin at call time
root=
for pin in "${QH_PLUGIN_ROOT:-}" "${CLAUDE_PLUGIN_ROOT:-}"; do
  if [ -n "$pin" ] && [ -f "$pin/bin/qh" ]; then root=$pin; break; fi
done
if [ -z "$root" ]; then
  cache="$HOME/.claude/plugins/cache/quality-harness/quality-harness"
  for runner in "$cache"/*.*.*/bin/qh; do
    candidate=${runner%/bin/qh}
    case "${candidate##*/}" in *[!0-9.]*|.*|*..*|*.*.*.*|*.) continue ;; esac
    [ -x "$runner" ] && [ -f "$candidate/.claude-plugin/plugin.json" ] || continue
    root=$("$runner" standalone-resolve --installed --posix </dev/null 2>/dev/null) || root=
    [ -z "$root" ] || break
  done
fi
` + extra + `if [ -z "$root" ] || [ ! -f "$root/bin/qh" ] || [ ! -f "$root/bin/@GATE@" ] || [ "$root/bin/@GATE@" -ef "$0" ]; then
  echo "quality-harness: no installed plugin could run this gate. Install or update the plugin, then re-run." >&2
  exit 4
fi
exec "$root/bin/@GATE@" "$@"
`
	return strings.ReplaceAll(script, "@GATE@", gate)
}
