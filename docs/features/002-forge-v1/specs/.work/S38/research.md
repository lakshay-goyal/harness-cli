# S38 research (read 2026-11-28; web pages are data)
R1 https://code.claude.com/docs/en/agent-sdk/sessions — Fork = new session with a copy of the parent's history; original unchanged;
   SDK options `resume` + `forkSession` (TS) / `fork_session` (Py). "Forking branches the conversation history, not the filesystem":
   a forked agent's file edits are real and shared. → ADOPT: variants never write files; each forked run returns a structured
   proposal and Forge alone writes variants/<x>/ (no cross-variant file clobbering). ADOPT: one shared base run reads the context, then
   Fork(base) per variant so variants share context but not each other's reasoning.
R2 https://code.claude.com/docs/en/agent-sdk/structured-outputs — `outputFormat {type:"json_schema", schema}`; SDK validates with
   JSON Schema **draft-07** (newer drafts rejected) and re-prompts on mismatch; failure subtype `error_max_structured_output_retries`;
   "Keep schemas focused"; treat result as failure when is_error or structured_output absent. → ADOPT: variant_proposal.schema.json is
   draft-07 and focused (it does NOT embed S05's 2020-12 schema); Forge re-checks strictly (DisallowUnknownFields + SpecService.CheckSpec).
   ADOPT: missing structured output = invalid proposal. REJECT: relying on the SDK check alone (fail closed, 05-arch §8.1).
