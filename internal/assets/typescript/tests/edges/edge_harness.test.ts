import { describe, test } from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, mkdir, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createSeededRandom, seedFromText } from "../../runtime/retry.ts";
import {
  EVAL_NODE_TIMEOUT_MS,
  INFRA_MARKER,
  MAX_QUOTED_VALUE_CHARACTERS,
  buildInputs,
  checkEdgeSample,
  evalNodeWithMain,
  generateSample,
  runEdgeTest,
  sampleVariant,
  selectPath,
  validateValue,
} from "./edge_harness.ts";
import type { EdgeCase, EvalNode, EvalOutcome, JsonSchema, SampleVariant } from "./edge_harness.ts";

const randomSource = { createSeededRandom, seedFromText };

// A seeded random function for one test.
function seededRandom(seedText: string): () => number {
  return createSeededRandom(seedFromText(seedText));
}

// The edge case used by the checkEdgeSample tests: next_post → draft → publish.
function demoEdgeCase(): EdgeCase {
  return {
    schema_version: 1,
    from: "draft",
    to: "publish",
    samples: 3,
    nodes: {
      next_post: { kind: "action", out_schema: "Row", inputs: [] },
      draft: { kind: "llm", out_schema: "Draft", inputs: [{ input: "row", producer: "next_post", path: [] }] },
      publish: { kind: "action", out_schema: "Result", inputs: [{ input: "text", producer: "draft", path: ["text"] }] },
    },
    schemas: {
      Row: { type: "object", required: ["id"], properties: { id: { type: "string" } } },
      Draft: {
        type: "object",
        required: ["text"],
        properties: { text: { type: "string", minLength: 1, maxLength: 20 }, link: { type: "string", format: "uri" } },
      },
      Result: { type: "object", required: ["post_id"], properties: { post_id: { type: "string" } } },
    },
  };
}

// A fake EvalNode: one handler per node id; the calls are recorded.
function fakeEvalNode(handlers: Record<string, (inputs: Record<string, unknown>) => EvalOutcome>, calls: Array<{ nodeId: string; inputs: Record<string, unknown> }>): EvalNode {
  return async (nodeId, inputs) => {
    calls.push({ nodeId, inputs });
    const handler = handlers[nodeId];
    if (handler === undefined) {
      return { error: `NoHandler: ${nodeId}` };
    }
    return handler(inputs);
  };
}

const goodDraftOutput = { text: "hello", link: "https://example.com/a" };
const goodHandlers = {
  draft: () => ({ output: goodDraftOutput }),
  publish: () => ({ output: { post_id: "p1" } }),
};

describe("generateSample", () => {
  const variants: SampleVariant[] = ["typical", "minimal", "maximal"];
  const schemas: Record<string, JsonSchema> = {
    "plain string": { type: "string" },
    "bounded string": { type: "string", minLength: 2, maxLength: 10 },
    "long minimum, no maximum": { type: "string", minLength: 50 },
    "long minimum and maximum": { type: "string", minLength: 100, maxLength: 120 },
    "uri with maximum": { type: "string", format: "uri", maxLength: 30 },
    "uri with minimum": { type: "string", format: "uri", minLength: 40 },
    "email with minimum": { type: "string", format: "email", minLength: 30 },
    "email with maximum": { type: "string", format: "email", maxLength: 15 },
    "max length zero": { type: "string", maxLength: 0 },
    "one member enum": { type: "string", enum: ["only"] },
    "enum": { type: "string", enum: ["a", "b", "c"] },
    "date-time": { type: "string", format: "date-time" },
    "uri": { type: "string", format: "uri" },
    "email": { type: "string", format: "email" },
    "unknown format": { type: "string", format: "hostname" },
    "integer": { type: "integer" },
    "number": { type: "number" },
    "boolean": { type: "boolean" },
    "null": { type: "null" },
    "array": { type: "array", items: { type: "string", minLength: 1 } },
    "object": {
      type: "object",
      required: ["a"],
      properties: { a: { type: "string" }, b: { type: "integer" }, c: { type: "array", items: { type: "boolean" } } },
    },
  };

  test("every variant of every schema validates, for 50 seeds (T17, E26, E39)", () => {
    for (const [name, schema] of Object.entries(schemas)) {
      for (const variant of variants) {
        for (let seed = 0; seed < 50; seed += 1) {
          const value = generateSample(schema, seededRandom(`${name}:${seed}`), variant);
          assert.deepEqual(validateValue(value, schema, "$"), [], `${name} ${variant} seed ${seed}: ${JSON.stringify(value)}`);
        }
      }
    }
  });

  test("the same seed gives the same value (T17)", () => {
    for (const schema of Object.values(schemas)) {
      for (const variant of variants) {
        const first = generateSample(schema, seededRandom("same"), variant);
        const second = generateSample(schema, seededRandom("same"), variant);
        assert.deepEqual(first, second);
      }
    }
  });

  test("variants follow the lengths and item counts of R21 (T17)", () => {
    const bounded = schemas["bounded string"];
    assert.equal((generateSample(bounded, seededRandom("x"), "minimal") as string).length, 2);
    assert.equal((generateSample(bounded, seededRandom("x"), "maximal") as string).length, 10);
    assert.equal((generateSample({ type: "string" }, seededRandom("x"), "maximal") as string).length, 64);
    assert.equal((generateSample(schemas["max length zero"], seededRandom("x"), "maximal") as string).length, 0);
    const array = schemas["array"];
    assert.equal((generateSample(array, seededRandom("x"), "minimal") as unknown[]).length, 0);
    assert.equal((generateSample(array, seededRandom("x"), "typical") as unknown[]).length, 1);
    assert.equal((generateSample(array, seededRandom("x"), "maximal") as unknown[]).length, 3);
  });

  test("objects: minimal omits optional properties, typical and maximal fill them (T17)", () => {
    const objectSchema = schemas["object"];
    assert.deepEqual(Object.keys(generateSample(objectSchema, seededRandom("x"), "minimal") as object), ["a"]);
    assert.deepEqual(Object.keys(generateSample(objectSchema, seededRandom("x"), "typical") as object).sort(), ["a", "b", "c"]);
    assert.deepEqual(Object.keys(generateSample(objectSchema, seededRandom("x"), "maximal") as object).sort(), ["a", "b", "c"]);
  });

  test("formats, enum and numbers (T17)", () => {
    const random = seededRandom("formats");
    assert.match(generateSample(schemas["date-time"], random, "typical") as string, /^2026-/);
    assert.match(generateSample(schemas["uri"], random, "typical") as string, /^https:\/\/example\.com\//);
    assert.match(generateSample(schemas["email"], random, "typical") as string, /@example\.com$/);
    assert.equal(generateSample(schemas["one member enum"], random, "minimal"), "only");
    assert.equal(generateSample(schemas["null"], random, "typical"), null);
    const integer = generateSample(schemas["integer"], random, "typical") as number;
    assert.ok(Number.isInteger(integer) && integer >= 0 && integer <= 1000);
  });

  test("sampleVariant cycles typical, minimal, maximal (T17, D06)", () => {
    assert.deepEqual([0, 1, 2, 3, 4, 5].map(sampleVariant), ["typical", "minimal", "maximal", "typical", "minimal", "maximal"]);
  });
});

describe("validateValue", () => {
  test("reports each broken rule with its path (T18)", () => {
    const schema: JsonSchema = {
      type: "object",
      required: ["name", "missing"],
      properties: {
        name: { type: "string", minLength: 3, maxLength: 5 },
        kind: { type: "string", enum: ["a", "b"] },
        tags: { type: "array", items: { type: "string" } },
        age: { type: "integer" },
        link: { type: "string", format: "uri" },
        when: { type: "string", format: "date-time" },
        mail: { type: "string", format: "email" },
        free: { type: "string", format: "hostname" },
      },
    };

    const problems = validateValue(
      { name: "ab", kind: "z", tags: ["ok", 5], age: 1.5, link: "not a url", when: "yesterday", mail: "no-at-sign", free: "anything goes" },
      schema,
      "$",
    );

    assert.ok(problems.includes("$.missing is required"), problems.join("\n"));
    assert.ok(problems.some((problem) => problem.startsWith("$.name")), "minLength");
    assert.ok(problems.some((problem) => problem.startsWith("$.kind")), "enum");
    assert.ok(problems.some((problem) => problem.startsWith("$.tags[1]")), "items");
    assert.ok(problems.some((problem) => problem.startsWith("$.age")), "integer");
    assert.ok(problems.includes("$.link is not a uri"), problems.join("\n"));
    assert.ok(problems.some((problem) => problem.startsWith("$.when") && problem.includes("date-time")), "date-time");
    assert.ok(problems.some((problem) => problem.startsWith("$.mail") && problem.includes("email")), "email");
    assert.ok(!problems.some((problem) => problem.startsWith("$.free")), "unknown formats are ignored");
    assert.equal(validateValue({ name: "toolong" }, schema, "$").some((problem) => problem.startsWith("$.name")), true, "maxLength");
  });

  test("a wrong type is reported once, not its children (T18)", () => {
    assert.equal(validateValue("text", { type: "object", properties: { a: { type: "string" } } }, "$").length, 1);
    assert.equal(validateValue(null, { type: "string" }, "$").length, 1);
    assert.deepEqual(validateValue(null, { type: "null" }, "$"), []);
  });

  test("quotes at most 200 characters of a value, then an ellipsis (T18, E27)", () => {
    const problems = validateValue("a".repeat(10_000), { type: "string", enum: ["x"] }, "$");

    assert.equal(MAX_QUOTED_VALUE_CHARACTERS, 200);
    assert.equal(problems.length, 1);
    assert.ok(problems[0].includes("a".repeat(200) + "…"), problems[0].slice(0, 300));
    assert.ok(!problems[0].includes("a".repeat(201)));
  });

  test("length rules count code points, not UTF-16 units (T36, E29)", () => {
    const oneEmoji = "😀";
    assert.deepEqual(validateValue(oneEmoji, { type: "string", maxLength: 1 }, "$"), []);
    assert.deepEqual(validateValue(oneEmoji, { type: "string", minLength: 1, maxLength: 1 }, "$"), []);
    assert.equal(validateValue(oneEmoji, { type: "string", minLength: 2 }, "$").length, 1);
    assert.equal(validateValue(oneEmoji + oneEmoji, { type: "string", maxLength: 1 }, "$").length, 1);
  });

  test("date-time accepts offsets and fractions, and rejects dates, bad months and leap seconds (T46, E40)", () => {
    const dateTime: JsonSchema = { type: "string", format: "date-time" };
    for (const good of ["2026-01-01T00:00:00Z", "2026-01-01T00:00:00+01:00", "2026-01-01T00:00:00.123-05:30"]) {
      assert.deepEqual(validateValue(good, dateTime, "$"), [], good);
    }
    for (const bad of ["2026-01-01", "2026-13-01T00:00:00Z", "2026-12-31T23:59:60Z", "2026-01-01 00:00:00Z"]) {
      assert.equal(validateValue(bad, dateTime, "$").length, 1, bad);
    }
  });

  test("uri and email shapes (T18)", () => {
    assert.deepEqual(validateValue("https://example.com/a?b=1", { type: "string", format: "uri" }, "$"), []);
    assert.equal(validateValue("example.com/a", { type: "string", format: "uri" }, "$").length, 1);
    assert.deepEqual(validateValue("a@b.co", { type: "string", format: "email" }, "$"), []);
    for (const bad of ["@b.co", "a@", "a@@b", "plain"]) {
      assert.equal(validateValue(bad, { type: "string", format: "email" }, "$").length, 1, bad);
    }
  });
});

describe("selectPath and buildInputs", () => {
  test("selectPath finds nested fields and reports missing ones (T19)", () => {
    assert.deepEqual(selectPath({ a: { b: 5 } }, ["a", "b"]), { found: true, value: 5 });
    assert.deepEqual(selectPath({ a: 1 }, []), { found: true, value: { a: 1 } });
    assert.equal(selectPath({ a: 1 }, ["b"]).found, false);
    assert.equal(selectPath({ a: [1] }, ["a", "0"]).found, false);
    assert.equal(selectPath(null, ["a"]).found, false);
    assert.equal(selectPath("text", ["length"]).found, false);
  });

  test("buildInputs takes the real output for the producer and samples for others (T19, E15)", () => {
    const edgeCase = demoEdgeCase();
    edgeCase.nodes["publish"].inputs.push({ input: "row", producer: "next_post", path: [] });
    edgeCase.nodes["publish"].inputs.push({ input: "whole", producer: "draft", path: [] });

    const inputs = buildInputs(edgeCase.nodes["publish"], edgeCase, { draft: goodDraftOutput }, seededRandom("b"), "typical");

    assert.equal(inputs["text"], "hello");
    assert.deepEqual(inputs["whole"], goodDraftOutput);
    assert.deepEqual(validateValue(inputs["row"], edgeCase.schemas["Row"], "$"), []);
    assert.deepEqual(Object.keys(inputs).sort(), ["row", "text", "whole"]);
  });

  test("buildInputs gives a producer with no inputs an empty record (T19)", () => {
    const edgeCase = demoEdgeCase();
    assert.deepEqual(buildInputs(edgeCase.nodes["next_post"], edgeCase, {}, seededRandom("b"), "typical"), {});
  });
});

describe("checkEdgeSample", () => {
  test("a good pair resolves and runs the producer, then the consumer (T20)", async () => {
    const calls: Array<{ nodeId: string; inputs: Record<string, unknown> }> = [];

    await checkEdgeSample(demoEdgeCase(), 0, fakeEvalNode(goodHandlers, calls), randomSource);

    assert.deepEqual(calls.map((call) => call.nodeId), ["draft", "publish"]);
    assert.equal(calls[1].inputs["text"], "hello");
  });

  test("fails when the producer reports an error (T20, E20)", async () => {
    const handlers = { ...goodHandlers, draft: () => ({ error: "LlmError: boom" }) };
    await assert.rejects(checkEdgeSample(demoEdgeCase(), 1, fakeEvalNode(handlers, []), randomSource), {
      message: "producer draft failed on sample 1: LlmError: boom",
    });
  });

  test("fails when the producer output breaks its schema (T20, E21)", async () => {
    const missingText = { ...goodHandlers, draft: () => ({ output: { link: "https://example.com/a" } }) };
    const badLink = { ...goodHandlers, draft: () => ({ output: { text: "hi", link: "not a url" } }) };

    await assert.rejects(checkEdgeSample(demoEdgeCase(), 0, fakeEvalNode(missingText, []), randomSource), (error: Error) => {
      assert.ok(error.message.startsWith("producer draft output does not match Draft: "), error.message);
      assert.ok(error.message.includes("$.text is required"), error.message);
      return true;
    });
    await assert.rejects(checkEdgeSample(demoEdgeCase(), 0, fakeEvalNode(badLink, []), randomSource), (error: Error) => {
      assert.ok(error.message.includes("$.link is not a uri"), error.message);
      return true;
    });
  });

  test("fails when the consumer rejects the real output (T20, E22)", async () => {
    const handlers = { ...goodHandlers, publish: () => ({ error: "ConnectorCallError: status 422" }) };
    await assert.rejects(checkEdgeSample(demoEdgeCase(), 0, fakeEvalNode(handlers, []), randomSource), {
      message: "consumer publish rejected the output of draft on sample 0: ConnectorCallError: status 422",
    });
  });

  test("fails when the consumer output breaks its schema (T20, E23)", async () => {
    const handlers = { ...goodHandlers, publish: () => ({ output: {} }) };
    await assert.rejects(checkEdgeSample(demoEdgeCase(), 0, fakeEvalNode(handlers, []), randomSource), (error: Error) => {
      assert.ok(error.message.startsWith("consumer publish output does not match Result: "), error.message);
      assert.ok(error.message.includes("$.post_id is required"), error.message);
      return true;
    });
  });

  test("a producer error that starts with the infra marker is kept as it is (T20, R20)", async () => {
    const handlers = { ...goodHandlers, draft: () => ({ error: `${INFRA_MARKER} main.ts is missing` }) };
    await assert.rejects(checkEdgeSample(demoEdgeCase(), 0, fakeEvalNode(handlers, []), randomSource), (error: Error) => {
      assert.ok(error.message.startsWith(INFRA_MARKER), error.message);
      return true;
    });
  });

  test("a consumer binding to a producer without a node or schema gives a clear infra message (T42, E14)", async () => {
    const missingNode = demoEdgeCase();
    missingNode.nodes["publish"].inputs.push({ input: "other", producer: "ghost", path: [] });
    const missingSchema = demoEdgeCase();
    missingSchema.nodes["publish"].inputs.push({ input: "other", producer: "next_post", path: [] });
    delete missingSchema.schemas["Row"];

    for (const edgeCase of [missingNode, missingSchema]) {
      await assert.rejects(checkEdgeSample(edgeCase, 0, fakeEvalNode(goodHandlers, []), randomSource), (error: Error) => {
        assert.ok(error.message.startsWith(INFRA_MARKER), error.message);
        return true;
      });
    }
  });

  test("the same edge gives the same inputs on every run (T22, E25)", async () => {
    const firstCalls: Array<{ nodeId: string; inputs: Record<string, unknown> }> = [];
    const secondCalls: Array<{ nodeId: string; inputs: Record<string, unknown> }> = [];

    for (let sampleIndex = 0; sampleIndex < 3; sampleIndex += 1) {
      await checkEdgeSample(demoEdgeCase(), sampleIndex, fakeEvalNode(goodHandlers, firstCalls), randomSource);
      await checkEdgeSample(demoEdgeCase(), sampleIndex, fakeEvalNode(goodHandlers, secondCalls), randomSource);
    }

    assert.equal(firstCalls.length, 6);
    assert.deepEqual(firstCalls, secondCalls);
  });
});

describe("runEdgeTest", () => {
  test("rejects an unknown schema_version as an infra problem (§4.4)", () => {
    const wrongVersion = { ...demoEdgeCase(), schema_version: 2 } as unknown as EdgeCase;
    assert.throws(() => runEdgeTest(wrongVersion, randomSource, fakeEvalNode(goodHandlers, [])), {
      message: "[forge-infra] unsupported edge case schema_version 2",
    });
  });
});

// A temporary project folder whose src/main.ts is the given stub source.
async function stubProject(mainSource: string | null): Promise<string> {
  const projectDirectory = await mkdtemp(join(tmpdir(), "forge edge harness "));
  if (mainSource !== null) {
    await mkdir(join(projectDirectory, "src"), { recursive: true });
    await writeFile(join(projectDirectory, "src", "main.ts"), mainSource);
  }
  return projectDirectory;
}

// Stub source that prints the given JavaScript expression's lines, with the case inputs available as `inputs`.
function stubPrinting(body: string): string {
  return [
    'import { readFileSync } from "node:fs";',
    "const nodeId = process.argv[3];",
    "const inputs = JSON.parse(readFileSync(process.argv[5], 'utf8')).inputs;",
    body,
  ].join("\n");
}

async function evalWithStub(mainSource: string | null, timeoutMilliseconds?: number): Promise<EvalOutcome> {
  const projectDirectory = await stubProject(mainSource);
  try {
    return await evalNodeWithMain(projectDirectory, timeoutMilliseconds)("draft", { a: 1 });
  } finally {
    await rm(projectDirectory, { recursive: true, force: true });
  }
}

describe("evalNodeWithMain", () => {
  test("the defaults are 60 seconds and the infra marker (T21)", () => {
    assert.equal(EVAL_NODE_TIMEOUT_MS, 60_000);
    assert.equal(INFRA_MARKER, "[forge-infra]");
  });

  test("an ok line gives the output, and the case file holds the inputs (T21)", async () => {
    const outcome = await evalWithStub(
      stubPrinting('console.log(JSON.stringify({ schema_version: 1, node_id: nodeId, case_id: "", status: "ok", output: { echo: inputs } }));'),
    );
    assert.deepEqual(outcome, { output: { echo: { a: 1 } } });
  });

  test("a node_error line gives the error text (T21)", async () => {
    const outcome = await evalWithStub(
      stubPrinting('console.log(JSON.stringify({ schema_version: 1, node_id: nodeId, case_id: "", status: "node_error", error: "ConnectorCallError: status 422" }));'),
    );
    assert.deepEqual(outcome, { error: "ConnectorCallError: status 422" });
  });

  test("an error_infra line gives the marker and the infra text (T21)", async () => {
    const outcome = await evalWithStub(
      stubPrinting('console.log(JSON.stringify({ schema_version: 1, node_id: nodeId, case_id: "", status: "error_infra", infra_error: "WorkflowError: connector_not_configured" }));'),
    );
    assert.deepEqual(outcome, { error: "[forge-infra] WorkflowError: connector_not_configured" });
  });

  test("log lines before the result and blank lines after it are fine; only the last non-empty line counts (T21, E37)", async () => {
    const outcome = await evalWithStub(
      stubPrinting('console.log("starting up");\nconsole.log(JSON.stringify({ node_id: nodeId, status: "ok", output: 1 }));\nconsole.log("");\nconsole.log("   ");'),
    );
    assert.deepEqual(outcome, { output: 1 });
  });

  test("an ok line with a null output is a null output (T45, E37)", async () => {
    const outcome = await evalWithStub(stubPrinting('console.log(JSON.stringify({ node_id: nodeId, status: "ok", output: null }));'));
    assert.deepEqual(outcome, { output: null });
  });

  test("harness problems all start with the infra marker (T21, T45, E24, E37)", async () => {
    const problems: Record<string, string | null> = {
      "non-zero exit": stubPrinting("process.exit(3);"),
      "non-zero exit after a good line": stubPrinting('console.log(JSON.stringify({ node_id: nodeId, status: "ok", output: 1 }));\nprocess.exit(1);'),
      "no line": stubPrinting(""),
      "non-JSON line": stubPrinting('console.log("hello");'),
      "log noise after the result": stubPrinting('console.log(JSON.stringify({ node_id: nodeId, status: "ok", output: 1 }));\nconsole.log("bye");'),
      "wrong node id": stubPrinting('console.log(JSON.stringify({ node_id: "other", status: "ok", output: 1 }));'),
      "ok without output": stubPrinting('console.log(JSON.stringify({ node_id: nodeId, status: "ok" }));'),
      "unknown status": stubPrinting('console.log(JSON.stringify({ node_id: nodeId, status: "weird" }));'),
      "node_error without text": stubPrinting('console.log(JSON.stringify({ node_id: nodeId, status: "node_error" }));'),
      "a JSON array": stubPrinting("console.log('[1,2]');"),
      "more than 8 MiB on stdout": stubPrinting('process.stdout.write("x".repeat(9 * 1024 * 1024) + "\\n");'),
      "missing main.ts": null,
    };

    for (const [name, mainSource] of Object.entries(problems)) {
      const outcome = await evalWithStub(mainSource);
      assert.ok("error" in outcome && outcome.error.startsWith(INFRA_MARKER), `${name}: ${JSON.stringify(outcome).slice(0, 200)}`);
    }
  });

  test("a stub that sleeps past the timeout gives an infra problem (T21, E24, E38)", async () => {
    const outcome = await evalWithStub(stubPrinting("setTimeout(() => {}, 20000);"), 200);
    assert.ok("error" in outcome && outcome.error.startsWith(INFRA_MARKER), JSON.stringify(outcome));
  });
});
