package types

import (
	"context"
	"time"
)

// ProcessRequest is one program to run to the end.
type ProcessRequest struct {
	Command          []string      // program and arguments; never run through a shell
	WorkingDirectory string        // "" = Forge's working directory
	Env              []string      // nil = Forge's environment
	Stdin            []byte        // nil = no input
	Timeout          time.Duration // 0 = only the context limits it
	MaxOutputBytes   int           // per stream; 0 = defaultMaxOutputBytes
}

// NodeRunRequest is one run of node.
type NodeRunRequest struct {
	Program     string        // the program to start instead of the runner's own; "" = the runner's own
	Directory   string        // the folder node runs in
	Arguments   []string      // arguments after the node program, for example ["src/main.ts", "--check"]
	Environment []string      // nil = the runner's own: a few harmless variables for a check runner, else Forge's whole environment
	Timeout     time.Duration // 0 = only the context limits it
}

// ProcessResult is what the program did.
type ProcessResult struct {
	ExitCode        int // -1 when killed by a signal
	Stdout, Stderr  []byte
	StdoutTruncated bool
	StderrTruncated bool
}

// NodeRunResult is what node did. A non-zero exit code is a result, not an error.
type NodeRunResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	Duration time.Duration
}

// ProcessRunner runs external programs. S34 (node) and S51 (crontab, launchctl) reuse it.
type ProcessRunner interface {
	// Run starts the program, waits for it to exit and returns its exit code and output.
	Run(ctx context.Context, request ProcessRequest) (ProcessResult, error)
	// LookPath returns the full path of a program, as exec.LookPath does.
	LookPath(program string) (string, error)
}

// NodeRunner runs generated TypeScript with node. It holds no business rules (S34 D15).
type NodeRunner interface {
	// Run runs [node, arguments…] and returns what node did; errors from the process runner come back unchanged.
	Run(ctx context.Context, request NodeRunRequest) (NodeRunResult, error)
	// CheckVersion runs `node --version` and returns its stdout trimmed. A non-zero exit is
	// *apperrors.ErrNodeVersionUnreadable; a program that cannot start comes back as the raw error.
	CheckVersion(ctx context.Context) (string, error)
}

// GitRunner runs the two git commands forge init needs. It holds no business rules (like NodeRunner).
type GitRunner interface {
	// IsInsideRepository runs `git rev-parse --is-inside-work-tree` in directory.
	IsInsideRepository(ctx context.Context, directory string) (bool, error)
	// InitRepository runs `git init` in directory; a non-zero exit is *sharederrors.ErrGitCommandFailed.
	InitRepository(ctx context.Context, directory string) error
}
