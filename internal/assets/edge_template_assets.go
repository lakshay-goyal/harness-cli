package assets

import _ "embed"

// EdgeHarnessTS is the shared L2 edge-test harness, copied to tests/edges/edge_harness.ts.
//
//go:embed typescript/tests/edges/edge_harness.ts
var EdgeHarnessTS []byte

// EdgeTestTemplate is the per-edge test file; EdgeCaseMarker is replaced with the edge case JSON.
//
//go:embed typescript/tests/edges/edge.test.ts.tmpl
var EdgeTestTemplate []byte

// EdgeCaseMarker appears exactly once in EdgeTestTemplate.
const EdgeCaseMarker = "/*FORGE_EDGE_CASE*/"
