// Standalone positive control for the native process observer. The real plugin
// no longer delegates a hook to Node. Exercise the same launcher and observer
// with an explicit project-owned command in the isolated control plugin.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/D3-lt/quality-harness/core/hooks"
)

func main() {
	script := filepath.Join(os.Getenv("CLAUDE_PLUGIN_ROOT"), "scripts", "run-shell-hook.mjs")
	child := hooks.RunBounded(hooks.Process{Name: os.Getenv("QH_CONTROL_NODE"), Args: []string{script}, Stdout: os.Stdout, Stderr: os.Stderr, Timeout: 15 * time.Second})
	if child.Err != nil || !child.Ended || child.Left {
		fmt.Fprintln(os.Stderr, "observation control failed", child.Err)
		os.Exit(1)
	}
	os.Exit(child.Code)
}
