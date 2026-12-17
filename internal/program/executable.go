// Package program names the running Forge program, so commands shown to a person use its full path and never a
// bare "forge" that may belong to another tool.
package program

import (
	"os"
	"path/filepath"
	"strings"
)

// Executable returns the full path of the running binary, with symbolic links resolved when possible. When the
// operating system cannot report it, the program path from the command line is made absolute instead.
func Executable() string {
	if path, err := os.Executable(); err == nil && strings.TrimSpace(path) != "" {
		if resolved, resolveErr := filepath.EvalSymlinks(path); resolveErr == nil && resolved != "" {
			return resolved
		}
		return path
	}
	if len(os.Args) > 0 && strings.TrimSpace(os.Args[0]) != "" {
		if absolute, err := filepath.Abs(os.Args[0]); err == nil {
			return absolute
		}
		return os.Args[0]
	}
	if absolute, err := filepath.Abs("forge"); err == nil {
		return absolute
	}
	return "forge"
}

// Command returns the running program with arguments, for example "/opt/forge/bin/forge login".
func Command(arguments string) string {
	if arguments == "" {
		return Executable()
	}
	return Executable() + " " + arguments
}
