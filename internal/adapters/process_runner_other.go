//go:build !unix

package adapters

import "os/exec"

// configureProcessGroup does nothing here: the default cancel kills the program itself.
func configureProcessGroup(command *exec.Cmd) {}
