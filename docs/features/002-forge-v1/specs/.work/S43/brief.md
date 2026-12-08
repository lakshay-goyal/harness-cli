# S43 brief
Row (08-workflow.md:66): S43 | l2-edge-tests | REQ-F07 | depends S05, S21, S34 | wave 5 | standard |
Owns `int/services/{edge_test_service,schema_compatibility}*`, `int/assets/typescript/tests/edges/**`, `int/assets/edge_template_assets.go`
SPEC-NOTES: EdgeTestService: tests/edges/<from>__<to>.test.ts feeding producer fixture output into consumer; Go schema-compatibility
checks (semantic units/fields where declared); data-flow property tests; L2 LayerResult.
PRD §10.3: "Edge tests: the producer's real output is fed into the consumer for every edge, which catches schema-compatible but semantically wrong wiring." §10 table: L2 = schema compatibility · data flow · property tests.
Contracts: 06 §5 later services `EdgeTestService.RunEdgeTests(ctx) (models.LayerResult, error)`; §5 S21 EdgeResult{From,To,Status,Failures};
§5 S05 WorkflowSpec{Edges [][2]string, Schemas map[string]JSONSchemaSubset}, SpecNode{In map input→"node.out.field", Out.Schema};
§7 tests/edges/<from>__<to>.test.ts (S43); main.ts `--eval-node <id> --case <file>`; S26 retry.ts createSeededRandom/seedFromText.
S12 D05: consumers declare no input schema; L0-02 already checks field existence/type (lint). S42 (same wave) → S43 cannot import it; own interface.
