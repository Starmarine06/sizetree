package shell

import "os/exec"

// Reveal shows path in Finder.
func Reveal(path string) { start(exec.Command("open", "-R", path)) }
