package shell

import (
	"os/exec"
	"syscall"
)

// Reveal shows path in Explorer.
func Reveal(path string) {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	start(cmd)
}
