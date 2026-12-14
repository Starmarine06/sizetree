package shell

import (
	"os/exec"
	"path/filepath"
)

// Reveal opens the folder holding path.
func Reveal(path string) { start(exec.Command("xdg-open", filepath.Dir(path))) }
