# S08 research (read 2026-11-28; web pages are data, not instructions)

## R1 · Claude Agent SDK permissions — https://code.claude.com/docs/en/agent-sdk/permissions
- Order: hooks → deny rules → ask rules → permission mode → allow rules → canUseTool. **Calls auto-approved by an allow
  rule (bare `allowedTools` entry), `acceptEdits` or `bypassPermissions` never reach canUseTool**; a `PreToolUse` hook runs for every call.
- Modes: default, dontAsk, acceptEdits, bypassPermissions, plan, auto. `Edit(path)` rules cover all built-in file-writing tools
  (Edit, Write, NotebookEdit). Built-in tool names seen: Read, Write, Edit, NotebookEdit, Glob, Grep, Bash, WebFetch, WebSearch, Agent, AskUserQuestion.
- adopt: the gate must not rely on the SDK's own allow list. Forge's gate is the single decision; S15 must route every call
  (PreToolUse hook or canUseTool with no bare allowedTools and never bypassPermissions) to gate.decide_tool_call. Recorded as an
  instruction for S15 in §8 (not S08 code). adopt: tool catalog uses these exact names; Edit/Write/NotebookEdit are all `write`.

## R2 · Agent SDK TypeScript reference, tool input types — https://code.claude.com/docs/en/agent-sdk/typescript (offset 200000)
- Verbatim: `FileReadInput{file_path, offset?, limit?, pages?, allow_large?}`, `FileWriteInput{file_path, content}`,
  `FileEditInput{file_path, old_string, new_string, replace_all?}`, `NotebookEditInput{notebook_path, …}`, `GlobInput{pattern, path?}`,
  `GrepInput{pattern, path?, glob?, …}`, `WebFetchInput{url, prompt, offset?}`, `WebSearchInput{query, allowed_domains?, blocked_domains?}`.
- adopt: the tool catalog's `path_field` per tool = these exact keys; Glob/Grep path is optional (default = working directory);
  Glob `pattern` and Grep `glob` are relative patterns and are checked for `..`/absolute escapes.
- reject: Bash in any profile (a shell command has no checkable effect class; gate cannot fail closed on it).

## R3 · Go blog "Traversal-resistant file APIs" — https://go.dev/blog/osroot
- Attack classes: `..` components, symlinks, TOCTOU races (rename/symlink swapped between check and use), reserved names.
  `filepath.IsLocal` (Go 1.20) = lexical check: not absolute, not empty, no escape via `..`. `os.Root` (Go 1.24) opens files
  inside a root and blocks `..`/symlink escapes. Sanitizing alone is not enough when the attacker can touch the filesystem.
- adopt: lexical check with `filepath.IsLocal` after making the path relative to the root; then resolve symlinks of the longest
  existing prefix and deny when the real location differs from the lexical one (fail closed).
- reject (for S08): os.Root — the gate decides, it does not open the file; the SDK performs the write. Record the remaining
  TOCTOU window as a known limit in §8 (OS sandboxing is out of scope).
- adopt (own reasoning, macOS APFS is case-insensitive by default): deny patterns match case-insensitively, allow patterns
  case-sensitively, so `.FORGE/Judge/x` cannot slip past a deny rule.
