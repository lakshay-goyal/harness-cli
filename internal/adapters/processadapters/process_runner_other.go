//go:build !unix

package processadapters

import "os/exec"

// configureProcessGroup does nothing here: the default cancel kills the program itself.
func configureProcessGroup(command *exec.Cmd) {}
