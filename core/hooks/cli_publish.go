package hooks

import (
	"os"
	"strings"
	"time"
)

// RunPublishCLI records commits in the session that owns this repository.
// It is a post-commit observer. It never refuses a Git operation.
func RunPublishCLI(args []string) int {
	session := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if len(args) == 0 || args[0] != "post-commit" || session == "" {
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		return 0
	}
	owner := ""
	common := git(10*time.Second, nil, "-C", cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if root := strings.TrimSpace(common.stdout); common.err == nil && common.status == 0 && root != "" && isDir(root) {
		root = canonical(root)
		if events := readEvents(root, session); len(events.E) > 0 || !events.Complete {
			owner = root
		}
	}
	if owner == "" {
		if len(readEvents(cwd, session).E) == 0 {
			return 0
		}
		owner = cwd
	}
	head := git(10*time.Second, nil, "rev-parse", "HEAD")
	if sha := strings.TrimSpace(head.stdout); head.err == nil && head.status == 0 && bsFullSha.MatchString(sha) {
		appendEvent(owner, session, O("event", "commit.made", "sha", sha))
	}
	return 0
}
