# S08 · Agent profiles and the tool-call gate: what was built

Spec: `specs/S08-agent-profiles-tool-gate.md` · tests: `specs/S08-agent-profiles-tool-gate.tests.md` · built by `feature-execute` on 2026-12-09.

S08 gives Forge seven named agent profiles (model, prompt, tools, permissions, budgets, external-write policy)
and one gate that answers allow, deny or capture for every agent tool call. Nothing is wired yet: no command
changes and no new exit code. The wire-wave spec (S11) builds the services in `app.go`.

## Commands
None. `forge` prints and exits exactly as before.

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/agent_profile.go` | `AgentProfile`, the seven names, modes, external-write policies, sources, `AgentProfileNames()` (sorted) |
| model | `internal/models/tool_call.go` | `ToolCallRequest`, `ToolCallDecision` (wire names of §4.2), `ToolDefinition`, `ToolCatalog`, effect classes, the 22 `Rule*` codes |
| errors | `internal/apperrors/profile_errors.go` | `ErrProfileNotFound` (3), `ErrInvalidProfile` (2), `ErrLoadingProfile`, `ErrLoadingSystemPrompt`, `ErrLoadingToolCatalog` (1) |
| asset | `internal/assets/profiles/{interviewer,researcher,architect,builder,verifier,judge,spec_reviewer}.yaml` | The §4.4 values |
| asset | `internal/assets/profiles/*.md` | Seven system prompts (20–22 lines), each with the untrusted-data sentence |
| asset | `internal/assets/profiles/tools.yaml` | The eight SDK tools of §4.5 (no `Bash`, no `Agent`) |
| asset | `internal/assets/profile_assets.go` | `ProfileFiles embed.FS` |
| repository | `internal/repositories/profile_repository.go` | `ProfileRepository` (override first, else embedded), `ProfileDecodeError`, `ProfileSourceText` |
| service | `internal/services/profile_service.go` + `_guards.go` | `ProfileService`: `GetProfile`, `ListProfiles`, `GetSystemPrompt`, `GetToolCatalog`; every §4.3 / §4.5 rule, all problems collected |
| service | `internal/services/tool_gate_service.go` + `_guards.go` | `ToolGateService.DecideToolCall` (the 9-step story), logging, path classification, `**` matcher, `ResolveExistingPath`; one guard function per decision step |
| test helper | `internal/testutil/profile_fakes.go` | Written by feature-tdd (§4.12) |

Per D39 the gate's service code is two files (`tool_gate_service.go`, `tool_gate_service_guards.go`) instead of the
three of §5 (`_rules.go`, `_paths.go`). Every §4 name and signature is unchanged.

## Rules
- **Profiles.** An override `.forge/profiles/<name>.yaml` replaces the whole embedded profile (`Source: override`).
  Unknown keys, a bad schema version, a name that is not one of the seven or not the file name, a blank model, a
  prompt file that is not a plain `*.md` name, an unknown mode or policy, a tool not in the catalog or listed twice,
  a non-read tool or any allowlist in `readonly`, an allowlist pattern outside `.forge/` in `plan`, a bad pattern
  (including more than two `**` segments, which would make matching slow) and budgets ≤ 0 all give
  `ErrInvalidProfile` listing every problem. An override file with an unknown name
  (`hacker.yaml`, `Builder.yaml`) makes `ListProfiles` fail with `ErrInvalidProfile`; an override folder that
  cannot be listed gives `ErrLoadingProfile` naming `.forge/profiles/*.yaml`. `ListProfiles` loads the tool catalog once.
- **Prompts.** An override profile's prompt is read from `.forge/profiles/` first, then the embedded files; an embedded
  profile's prompt only from the embedded files. A missing or blank prompt is `ErrLoadingSystemPrompt`.
- **The gate** never returns an error. Order (first match wins): settings → request shape → catalog → profile →
  tool in catalog → tool allowed → effect (the stronger of catalog and request) → external write (live only in
  `deploy` with an `allow` profile; `deny` denies; otherwise capture with `Allow: false`) → no-path tools allowed →
  input object and string fields → target path (missing, mismatch, outside; a path starting with `~` is outside,
  because the SDK's file tools expand it to a home folder) → symlink check → glob pattern escapes (also through
  `{..,x}` and a leading `~`) → read denylist (case-folded; a read or write of `.` or a folder above a denied folder
  is denied too, R17) →
  reads allowed → writes: readonly, protected paths (§4.6, case-folded), plan mode, allowlist (case-sensitive).
- **Logging.** Deny at warn, capture at info, allow at debug, with phase, profile, tool, rule, target path and
  reason. The tool input is never logged. Catalog, profile and resolver failures are also logged at error.
- **Concurrency.** The gate holds no mutable state and re-reads the profile on every call.

## Data on disk
- Read: `.forge/profiles/<name>.yaml` and `.forge/profiles/<file>.md` (optional overrides). Nothing is written.
- Embedded: `profiles/*.yaml`, `profiles/*.md`, `profiles/tools.yaml`.

## Wiring notes (for S11)
```go
profileRepository := repositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles)
profileService := services.NewProfileService(profileRepository, logger)
toolGateService := services.NewToolGateService(profileService,
    services.ToolGateSettings{ProjectDirectory: <abs FORGE_PROJECT_DIR>, ForgeDirectory: <abs FORGE_DIR>},
    services.ResolveExistingPath, logger)
```
S15 must send every SDK tool call to `gate.decide_tool_call` (no bare `allowedTools`, never `bypassPermissions`).

## How to try it
```bash
go test ./internal/... -run 'Profile|ToolGate|DecideToolCall|ToolCatalog|MatchPathPattern|ClassifyTargetPath|ResolveExistingPath' -v
go test -race ./internal/repositories/... ./internal/services/...
```

## Check results
33/33 manifest rows green. `make verify` exit 0: fmt-check, vet, build, test, test-race, e2e and cover (88.6%)
passed. `typescript-sidecar`, `python-sidecar`, `typescript-runtime`: NOT RUN (no tests in those folders yet).
`lint`: NOT RUN (golangci-lint is not installed).
