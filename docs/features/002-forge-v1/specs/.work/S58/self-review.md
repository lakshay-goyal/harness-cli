# S58 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | finding | fix |
|---|---|---|---|---|
| F01 | minor | §4.1 | blank agent prompt gave an empty stub | stub falls back to "Write the prompt for <id> here." (fixed) |
| F02 | minor | §2 R25/R28 | succeeded run + failed record write: exit code | R28 says exit 1 explicitly; consistent with E40 |
| F03 | minor | §3 D10 | file-changing tools ⇒ write effects is an inference | sourced to §8.1 fail closed + PRD effects; reviewers may move to Q |
| F04 | ok | §5 | every file inside Owns (services/agent_sdk_target*, assets/agentsdk/**, agentsdk_assets.go, golden/agentsdk/**) + built doc | — |
| F05 | ok | §4 | no rename of 06-contracts names; reuses S34 errors, outputPathFor, renderedFile; no new exit code | — |
| F06 | risk | §4.1 | depends on S34 unexported helpers (schemaToJSONSchema signature unknown; renderedFile) | Q07 |
| F07 | risk | D18 | S57 (same wave) golden test may also define `-update` → panic; told via report | REVIEW FLAG |
No block/major. check_spec re-run: ok.
