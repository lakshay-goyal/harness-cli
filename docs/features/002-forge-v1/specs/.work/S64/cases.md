# S64 cases (full tables in ../../S64-adopt-existing.md)
Flow: validate path → guards (project exists, intake pending, no intent.yaml/spec.yaml) → read source (≤ 1 MiB) → kind (auto by extension)
→ n8n: ImportN8nWorkflow (reverse S57 table, lenient decode) | script: InferSpecFromScript (redacted source, architect, strict schema, 1 repair)
→ CheckSpec → build intent (assumptions) → CheckIntent → save prompts, intent.yaml, spec.yaml (cleanup on failure) → audit `adopted`
→ VerifyService.RunVerification(TopLayer L0) → print outcome; L0 fail → exit 6 after printing.
Edges: absolute path / `..` / blank; missing file; 1 MiB + 1; unknown extension; --kind bad; invalid JSON; JSON without nodes; empty nodes;
duplicate n8n names; name with spaces/emoji → snake id; ids colliding → _2; > 200 nodes; disabled node; two triggers; no trigger; cron with 6
fields; interval rule hours 2; unknown node type; lmChatOpenAi; ai_tool connection; connection to unknown name; onError continueErrorOutput;
retryOnFail; if node two outputs; wait resume webhook; wait 2 days; code node; prompt holding a secret; script > 256 KiB; architect stop
reason; structured output with unknown field; repair fails; CheckSpec problem from importer; intent.yaml exists; save fails half-way; L0 fail; L0 infra.
Q: Q01 ladder above L0 needs build + gates → adopt runs L0 only and prints next steps; Q02 no models file → outcome types in services;
Q03 assumption slots for spec fields use `spec.<path>`; Q04 autonomy assumed L0; Q05 no use-policy check (S24) here; Q06 services read the source through the project FileStore.
