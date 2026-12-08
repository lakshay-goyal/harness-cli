# S18 brief · codex-judge-adapter
Row (08-workflow.md:41): S18 | codex-judge-adapter | REQ-C05 | depends S07, S08 | wave 2 | standard |
Owns `internal/adapters/{codex_judge_adapter,core_judge_adapter,judge_adapter_factory,process_runner}*`, `internal/config/judge_config*`, `internal/apperrors/judge_errors.go`.
SPEC-NOTES: ProcessRunner (os/exec wrapper, reused by node runner/deployer); codexJudgeAdapter (`codex exec` non-interactive, JSON output, output schema file, read-only sandbox, temp dir with only materials; flags from `codex exec --help`, cited); coreJudgeAdapter (fresh context); factory falls back to core with FellBack=true, exit 9 only if both missing.
REQ-C05 (PRD §10.5, Q03): judges on a different model family, can't read the builder's session; codex adapter + fallback + fell_back flag.
03-answers Q03 / decisions D03: `codex exec --json --output-schema`; codex missing → fresh-context Claude judge, fell_back=true in every result and report. D08 judge fallback claude-sonnet-5-5. D12 cite flags.
06-contracts §4: FORGE_JUDGE codex (core, scripted), FORGE_CODEX_COMMAND codex, FORGE_JUDGE_FALLBACK_MODEL claude-sonnet-5-5. §5: NewCodexJudgeAdapter(codexCommand string, runner ProcessRunner) adapters.JudgeAdapter; NewCoreJudgeAdapter(core adapters.CoreAdapter, judgeProfile models.AgentProfile) adapters.JudgeAdapter.
S07 §4.2 JudgeAdapter/JudgeRequest{RunID, RubricText, MaterialsJSON, OutputSchemaJSON, Model}/JudgeResult{VerdictJSON, ModelFamily, FellBack, Usage}; §4.4 NewScriptedJudgeAdapter(path) (JudgeAdapter, error); script path = FORGE_CORE_SCRIPT (config.CoreScriptEnvName).
S08: models.AgentProfile, ProfileJudge, judge profile Read/Glob/Grep readonly claude-sonnet-5-5 20 turns 100000 tokens.
S17 (same wave, not relied on): sidecar core requires absolute WorkingDirectory — core judge passes an absolute temp dir anyway.
