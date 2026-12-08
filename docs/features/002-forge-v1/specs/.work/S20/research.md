# S20 research (2026-11-28)
1. WebSearch "Go CLI ensure child process is stopped on exit os/exec cmd.Cancel WaitDelay" — https://go.dev/src/os/exec/exec.go , https://golang.org/issue/18874
   - Close the child explicitly on the normal exit path; Cancel/WaitDelay bound the wait. adopt: Execute closes the core once after the command (S17 flag). Process groups and signals stay in S09/S17. reject for S20 (not its files) → Q.
2. Local `go doc errors.Join` / `errors.As` (go1.26.5): Join drops nils, formats with newlines, As walks the tree first element first. adopt: errors.Join(commandError, closeError) keeps the command's exit code and prints one Error block.
