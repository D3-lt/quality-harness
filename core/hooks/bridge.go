// Hook-adjacent CLI entry points kept at the native boundary after the Node hook engine was retired.
package hooks

import (
	"fmt"
	"io"
	"os"
)

func RunBridge(tool string, args []string) int {
	switch tool {
	case "branch-state":
		return RunBranchState(args, os.Stdin, os.Stdout)
	case "shell-hook":
		if len(args) > 1 && args[0] == shkFactsGate && args[1] == "--batch" {
			return runArtifactBatch(os.Stdin, os.Stdout, os.Stderr, len(args) > 2 && args[2] == "--landing")
		}
		if shkNative(args) {
			return RunShellHookNative(args[0], os.Stdin, os.Stdout, os.Stderr)
		}
		name := "<missing>"
		if len(args) > 0 && args[0] != "" {
			name = args[0]
		}
		fmt.Fprintln(os.Stderr, "quality-harness: unsupported shell hook:", name)
		return 2
	default:
		fmt.Fprintln(os.Stderr, "qh: unknown hook CLI")
		return 2
	}
}

func RunReviewerGuard(stdin io.Reader, stderr io.Writer) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return 0
	}
	parsed, err := parseJSON(string(raw))
	if err != nil {
		return 0
	}
	input, ok := parsed.(*Obj)
	if !ok {
		return 0
	}
	if reason := readOnlyVerdict(input); reason != "" {
		fmt.Fprintln(stderr, "quality-harness reviewer guard: "+reason)
		return 2
	}
	return 0
}

func RecordMention(session, key string) bool {
	return firstMentionThisSession(session, key)
}
