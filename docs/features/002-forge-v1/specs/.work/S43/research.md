# S43 research (read 2026-11-28)
1. WebSearch "JSON Schema 2020-12 format annotation vs assertion" → https://datatracker.ietf.org/doc/html/draft-bhutton-json-schema-validation-00 and
   https://github.com/OAI/OpenAPI-Specification/pull/3726. Takeaway: `format` is an annotation by default; assertion is opt-in, and
   relaxed implementations ignore unknown formats. adopt: L2 asserts only date-time, uri, email (the "semantic where declared" part) and ignores other formats; a value with a declared format that fails is a fail.
2. WebSearch consumer-driven contracts → https://nordicapis.com/contract-testing-vs-schema-validation-know-the-difference/ ,
   https://jepemo.github.io/lessons/backend-and-api-architecture/015.html . Takeaway: schema comparison misses semantic mismatches;
   verify against the real provider implementation with the consumer's real usage. adopt: run the real producer code and feed its
   output to the real consumer code (not only a Go schema diff). reject: recording consumer expectations as a Pact file (no consumer input schema in S05; adds a format).
3. Prior art in repo: S42 research #3 (JUnit report traps) — reused through S42's NodeTestFileRunner; edge templates use the `[forge-infra]` marker (S42 D05).
