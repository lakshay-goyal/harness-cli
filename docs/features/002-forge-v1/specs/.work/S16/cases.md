# S16 cases (condensed; spec §2/§6/§7 is the full form)
EARS groups: framing (LineSplitter, 8 MiB skip, CRLF, blank) · stdout guard via fd dup · dispatch (hello first, -32600/-32601/-32001/-32602/-32603, notifications ignored) ·
capabilities registry (announce by SDK load; S31 adds text.extract) · agent.run validation, option mapping (ClaudeAgentOptions), events, result, ResultError, trailing raise ·
gate (PreToolUse hook + can_use_tool, 5 s, malformed, capture stub, abort) · budget · abort by task cancel · fork via fork_session · shutdown/EOF/SIGTERM/BrokenPipe · launcher version check.
Edge cases: same list as S15 E01–E48 adapted, plus BrokenPipeError on stdout, CancelledError inside the run, sync fork_session raising ValueError/FileNotFoundError, print() from a library, C-level write to fd 1.
Open questions: num_turns not on wire; success+is_error → error; budget counts input+output; SIGTERM exit 0; interpreter used to launch (default .venv/bin/python if present else python3); fork_session is sync (called inline); Windows out of scope.
