# S79 cases

## Design in one paragraph
TS: `startSpan` keeps the inputs on the OpenSpan; `finishSpan` carries them on the in-memory Span; `appendSpan` writes the
trace line without them (S27 format unchanged) and, only when the sibling `run.json` says `mode: "simulate"` and the span is
not `skipped`, appends a `NodeInputRecord` to `runs/<fire>/inputs.jsonl` beside the trace (sim state dir = sim run dir,
S34 D20). Go: S44's model gets `NodeInputRecord`; a new `SimulationNodeInputReader` reads that file. A new
`LabelEvalCaseService.ExtendEvalSets` reads S49 labels (newest session per run), finds the nearest upstream llm node of the
ledger node through `in` bindings, takes that node's recorded input for the same fire, redacts string values (S13),
canonicalises, ids the case `acceptance-<12 hex>` of sha256(node + "\n" + input), holds it out when digest[0] % 4 == 0,
merges into S40's visible/held-out files (update in place by id, skip input duplicates of other cases, never move a case),
plans everything before writing, writes only changed files. Command `forge eval labels` prints counts.

## EARS (become spec R01…R31)
TS tracing: keep inputs (R01); trace line unchanged (R02); simulate-only input record (R03); size/serialisability (R04);
readNodeInputs (R05). Go reader (R06–R07). Service: no labels (R08); label errors (R09); newest session (R10); spec errors (R11);
label guards → skips (R12–R13); target llm node (R14); inputs → skips (R15–R16); redaction + canonical (R17); id + split (R18);
case content (R19); same-id winner (R20); eval set path/missing/corrupt (R21–R22); merge (R23–R24); cancel (R25);
write only changes + error (R26); logs (R27); result (R28). Command (R29–R31).

## Edge cases → see spec §6 E01–E35 (checklist: empty/unicode E14 E26; missing/corrupt E01 E02 E13 E15 E17; twice E18;
halfway E24; bad values E05 E16 E33; wrong state E10 E15; exit codes all rows; paths E05 E16; time E20 (labeled_at order)).

## Open questions (no source → safe default)
Q01 node mapping (nearest upstream llm; ambiguous → skip) · Q02 split (hash 1-in-4, never moved) · Q03 expectation includes
shown output (500 runes) · Q04 missing visible set → skip, never create, never call core · Q05 not automatic after accept ·
Q06 no spec-version filter · Q07 builder can read .forge/sim (S08 not owned) · Q08 exact-input dedupe · Q09 no per-node cap ·
Q10 personal data beyond secrets not scrubbed · Q11 no --json · Q12 strict inputs decoding.
