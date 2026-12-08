# S08 cases (EARS ids map 1:1 to spec §2)
Profiles: R01 seven embedded load+validate · R02 embedded permission values exact · R03 override replaces · R04 invalid → exit 2 all problems ·
R05 unknown name → exit 3 · R06 storage fail → exit 1 + log · R07 system prompt (override dir first, fallback embedded, missing → exit 1) ·
R08 every prompt has the untrusted-data sentence · R09 tool catalog = SDK names + path fields.
Gate: R10 never errors; bad request → deny invalid_request · R11 load failure → deny + log Error · R12 tool_not_in_catalog / tool_not_allowed ·
R13 effect = stronger(catalog, request); external_write: deploy+allow → allow, profile deny → deny, else capture · R14 path missing/mismatch/outside/NUL/`..` →
deny · R15 symlink/resolver error → deny · R16 Glob pattern / Grep glob escape → deny · R17 deny list case-insensitive + ancestor dirs, all path tools ·
R18 writes: readonly, protected, plan outside .forge, not allowlisted → deny; allowlisted → allow · R19 misconfigured roots → deny ·
R20 logs: deny Warn, capture Info, allow Debug, never InputJSON · R21 wire JSON names.
Edge cases (edge-case-finder checklist): empty/blank fields; unknown enum; duplicate tools; override file name ≠ name; override for unknown name;
override missing prompt → embedded prompt; `.forge` dir outside project; `.forge` segment in project when forge dir elsewhere; absolute path inside
root; macOS /var → /private/var root symlink (compare relative real paths); case `.FORGE/Judge`; Grep without path → "." ancestor of deny;
Glob `../x`; write to `.forge/profiles/x.yaml` (self-escalation); write in readonly with misconfigured allowlist (defense in depth); InputJSON not object;
path field number; TargetPath disagrees with input; effect_class "delete"; sidecar downgrades write tool to "read" (ignored: stronger wins);
FailingFileStore; concurrent calls (stateless). TOCTOU window between decision and SDK write: known limit (research R3).
Open questions: Q01 protected paths list · Q02 overrides may widen permissions but hard rules stay · Q03 verifier/spec_reviewer model ·
Q04 budgets defaults · Q05 builder denied evals/** · Q06 override = whole-profile replace · Q07 only the seven names · Q08 S02 YAML helper name.
