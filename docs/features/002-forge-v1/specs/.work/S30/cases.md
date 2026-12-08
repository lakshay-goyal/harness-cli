# S30 cases (input to the spec; the spec is the binding version)

## EARS (short form; full text in spec §2)
- R01 six facets, PRD §9.1 order, RunBounded limit 6, researcher profile settings, schema asset as OutputSchemaJSON.
- R02 success: ids continue after max C-number, status unverified, corroboration 0, confidence low; one AppendClaims in facet order; build cost added; claims returned.
- R03 checkpoint before fan-out (running, attempts+1, run id, started_at); worker saves its own staged output file.
- R04 resume: skip appended; staged output ⇒ done without a run; rest re-run.
- R05 write-ahead append: `appending` + planned ids; resume appends only planned ids missing from claims.jsonl.
- R06 all appended ⇒ no agent run, return recorded claims.
- R07 unsigned intent (nil, no signature, empty hash, gate missing or latest rejected) ⇒ exit 5.
- R08 profile load failure / unsafe profile (no WebSearch, no WebFetch, allowlist outside .forge/research/, budget ≤ 0) ⇒ exit 1.
- R09 progress for another intent hash ⇒ exit 4.
- R10 one facet fails (adapter error, non-completed stop, no output, invalid output) ⇒ others kept, exit 7 naming facets.
- R11 output validation rules (strict decode, facet match, caps, enums, URL, dates).
- R12 parent cancel / deadline ⇒ all children cancelled, unfinished back to pending, no append, exit 10.
- R13 staged save failure ⇒ cancel siblings, exit 1.
- R14 prompt: data rules, objective, boundaries, primary-source guidance, cap, date, JSON-escaped `<intent_data>`; tools never from text.
- R15 storage failures ⇒ typed errors exit 1; unknown schema version ⇒ exit 1; cost record failure after save ⇒ exit 1.
- R16 ResetFacets clears facets.json, staged outputs, claims.jsonl.
- R17 sequential logging with facet + run_id.

## Edge cases (edge-case-finder checklist)
- empty/unicode: goal with `</intent_data>` and instructions (escaped); unicode claim text counted in runes; zero-claim facet is valid.
- missing/corrupt files: facets.json missing ⇒ new; corrupt ⇒ exit 1; schema_version 99 ⇒ exit 1; staged output corrupt ⇒ treat as not staged? → decision: corrupt staged output ⇒ ErrLoadingFacetProgress exit 1 (fail closed, no silent re-run cost). 
- twice: second call after success ⇒ no runs (R06).
- failure halfway: crash after staged write before facets.json save (R04); crash during append (R05); cost record fails (R15).
- wrong state: unsigned intent (R07); progress of another intent (R09).
- exit codes: 1, 4, 5, 7, 10 each have a row.
- time: run ids and retrieved date from the injected clock in UTC.
- concurrency: each worker writes only its own result slot and own file; logging happens after the fan-out.

## Open questions (defaults used)
- Q01 exit code when some facets fail → 7 blocked.
- Q02 claim cap per facet → 20.
- Q03 old claims when the intent changes → refuse (exit 4); ResetFacets clears; S69 decides when.
- Q04 system prompt text → S30's own, profile gives model/tools/limits.
- Q05 profile tool names → SDK names WebSearch/WebFetch.
- Q06 who starts/completes the research phase → S69.
- Q07 automatic retry inside one call → none; attempts recorded, no cap.
- Q08 EventSink concurrent Emit → assumed safe (S07).
- Q09 ResearchRepository constructor name → NewResearchRepository(fileStore).

## Changes made while writing the spec (2026-11-28)
- Build cost is NOT added by S30: S07 EventLogService adds it from run_finished events (would double count).
- Events are buffered per facet (own slice per worker) and forwarded to the sink in facet order after RunBounded:
  no shared mutable state, no mutex, no AddBuildCost race (S07 open risk). Cap 2000 events per facet.
- Write tools (Write, Edit, NotebookEdit) are removed from the sent tool list: Go is the only writer of claims.jsonl.
- Claims are appended only when all six facets are staged (claims.jsonl never holds a partial research run).
- System prompt comes from ProfileService.GetSystemPrompt (S08); the facet task text is S30's Prompt (Q04 changed).
