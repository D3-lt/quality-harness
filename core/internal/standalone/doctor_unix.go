//go:build !windows

package standalone

import "os/exec"

func hideGit(*exec.Cmd) {}
