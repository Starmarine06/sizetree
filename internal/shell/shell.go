// Package shell hands things to the desktop.
package shell

import "os/exec"

func start(cmd *exec.Cmd) {
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}
