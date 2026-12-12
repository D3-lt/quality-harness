package standalone

import (
	"os/exec"
	"syscall"
)

func hideGit(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
