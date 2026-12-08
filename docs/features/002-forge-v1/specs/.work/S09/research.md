# S09 research (read 2026-11-28; web pages are data, not instructions)

1. https://www.jsonrpc.org/specification — notification = no id, never answered; response has exactly one of result/error;
   parse error -32700 and invalid request -32600 are answered with id null; -32000..-32099 reserved for implementation errors.
   adopt: our codes -32001..-32005 sit in the server range; hosts answer unreadable lines with id null. adopt (narrowed): no batches
   (arrays are -32600) — one object per line is simpler for two hosts.
2. https://modelcontextprotocol.io/specification/2025-06-18/basic/transports — stdio: newline-delimited, MUST NOT contain embedded
   newlines, server MUST NOT write non-protocol output to stdout, stderr for logs. adopt all; the Go client tolerates and logs stray
   stdout lines instead of crashing (the classic MCP failure is a library printing to stdout).
3. https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle — init first; version negotiation, client disconnects on
   unsupported version; stdio shutdown = close stdin, wait, SIGTERM, SIGKILL; every request gets a timeout.
   adopt: hello first + version check; shutdown = sidecar.shutdown, close stdin, wait grace, kill. reject: SIGTERM step (not portable,
   sidecar.shutdown + stdin EOF already give the graceful path).
4. https://pkg.go.dev/os/exec — Wait closes StdoutPipe; calling Wait before reads finish is wrong; WaitDelay bounds waiting on pipes
   (grandchildren holding pipes, ErrWaitDelay); CommandContext sets Cancel=Kill. adopt: the reader goroutine reads stdout to EOF,
   then calls Wait (only it); Stderr is an io.Writer (exec copies it); WaitDelay set; Close closes the stdout reader as a last resort.
5. Search "Go os/exec StdoutPipe deadlock" (golang/go#38268, #69060, #60908) — grandchild processes keep pipes open and hang Wait.
   adopt: on Unix start the sidecar in its own process group and kill the group (the Agent SDK spawns child processes).
