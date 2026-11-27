// Package version holds the build information of the forge binary.
//
// The values are replaced at build time by the Makefile using -ldflags.
package version

// Version is the release version, for example "v0.1.0".
var Version = "dev"

// Commit is the git commit the binary was built from.
var Commit = "none"

// BuildDate is the date the binary was built.
var BuildDate = "unknown"
