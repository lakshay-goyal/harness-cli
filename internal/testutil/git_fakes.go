package testutil

import (
	"context"

	"harness_cli/internal/adapters/processadapters"
)

// FakeGitRunner is a GitRunner for tests. It records the directories it was asked about.
type FakeGitRunner struct {
	InsideRepository       bool     // answer of IsInsideRepository when InsideError is nil
	InsideError            error    // returned by IsInsideRepository when not nil
	InitError              error    // returned by InitRepository when not nil
	InsideCheckDirectories []string // every directory IsInsideRepository was called with, in order
	InitDirectories        []string // every directory InitRepository was called with, in order
}

// The compile-time check that the fake keeps the GitRunner shape.
var _ processadapters.GitRunner = (*FakeGitRunner)(nil)

// IsInsideRepository records the directory and returns the canned answer.
func (runner *FakeGitRunner) IsInsideRepository(ctx context.Context, directory string) (bool, error) {
	runner.InsideCheckDirectories = append(runner.InsideCheckDirectories, directory)
	if runner.InsideError != nil {
		return false, runner.InsideError
	}
	return runner.InsideRepository, nil
}

// InitRepository records the directory and returns the canned error, which may be nil.
func (runner *FakeGitRunner) InitRepository(ctx context.Context, directory string) error {
	runner.InitDirectories = append(runner.InitDirectories, directory)
	return runner.InitError
}
