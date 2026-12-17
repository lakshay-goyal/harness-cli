// Package program names the running Forge program, so commands shown to a person use its full path and never a
// bare "forge" that may belong to another tool.
package program

import (
	"os"
	"path/filepath"
)

// Executable returns the full path of the running binary, with symbolic links resolved when possible.
func Executable() string {
	path, err := os.Executable()
	if err != nil || path == "" {
		return "forge"
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil && resolved != "" {
		return resolved
	}
	return path
}

// Command returns the running program with arguments, for example "/opt/forge/bin/forge login".
func Command(arguments string) string {
	if arguments == "" {
		return Executable()
	}
	return Executable() + " " + arguments
}
