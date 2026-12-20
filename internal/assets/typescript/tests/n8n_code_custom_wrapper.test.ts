import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";

// The wrapper Forge puts around a code.custom source in an n8n Code node (internal/assets/blocks/code.custom/n8n_wrapper.js).
const wrapper = readFileSync(join(import.meta.dirname, "..", "..", "blocks", "code.custom", "n8n_wrapper.js"), "utf8");
const marker = "/*__FORGE_SOURCE__*/";

// runWrapped runs a source the way n8n runs a Code node: an async function body with $input in scope.
// n8n's Code node also has its old items variable (the incoming {json} wrappers) in the context around the code,
// and runs the code inside its own async function, as modelled here.
async function runWrapped(source: string, incoming: object[]): Promise<unknown> {
  const code = wrapper.replace(marker, () => source);
  const $input = { all: () => incoming.map((json) => ({ json })), first: () => ({ json: incoming[0] }) };
  const n8nItems = incoming.map((json) => ({ json }));
  const sandbox = new Function("$input", "items", "return (async () => {\n" + code + "\n})();");
  return sandbox($input, n8nItems);
}

const httpBody = [{ status: 200, body: "[11,22,33,44,55,66]" }];

test("a Forge-style source reads input and returns an object as one item", async () => {
  const source = "const ids = JSON.parse(input.body).slice(0, 2);\nreturn { items: ids.map((id) => ({ id: String(id) })) };";

  const items = await runWrapped(source, httpBody);

  assert.deepEqual(items, [{ json: { items: [{ id: "11" }, { id: "22" }] } }]);
});

test("an n8n-style source keeps its $input and [{json}] items", async () => {
  const source = "return JSON.parse($input.first().json.body).slice(0, 2).map((id) => ({ json: { id } }));";

  const items = await runWrapped(source, httpBody);

  assert.deepEqual(items, [{ json: { id: 11 } }, { json: { id: 22 } }]);
});

test("a source that only defines body(inputs, context) is called with the incoming items", async () => {
  const source = "async function body(inputs, context) {\n  return { count: inputs.items.length, context };\n}";

  const items = await runWrapped(source, [{ a: 1 }, { a: 2 }]);

  assert.deepEqual(items, [{ json: { count: 2, context: {} } }]);
});

test("a real items field on the incoming item wins over the list of incoming items", async () => {
  const source = "return { titles: input.items.map((entry) => entry.title) };";

  const items = await runWrapped(source, [{ items: [{ title: "a" }, { title: "b" }] }]);

  assert.deepEqual(items, [{ json: { titles: ["a", "b"] } }]);
});

test("a source declaring its own input, a promise, null and a plain value all give valid items", async () => {
  const cases: Array<[string, unknown]> = [
    ["const input = 5;\nreturn { input };", [{ json: { input: 5 } }]],
    ["return Promise.resolve({ ok: true });", [{ json: { ok: true } }]],
    ["return null;", [{ json: {} }]],
    ["// nothing returned", [{ json: {} }]],
    ["return 5;", [{ json: { value: 5 } }]],
    ['return ["a", "b"];', [{ json: { value: "a" } }, { json: { value: "b" } }]],
    ['return { json: "raw", status: 200 };', [{ json: { json: "raw", status: 200 } }]],
  ];
  for (const [source, want] of cases) {
    const items = await runWrapped(source, httpBody);

    assert.deepEqual(items, want, source);
  }
});

test("items is the list of incoming fields, not n8n's own {json} wrappers", async () => {
  const source = "return { first: items[0].body, count: items.length };";

  const result = await runWrapped(source, [{ status: 200, body: "{}" }]);

  assert.deepEqual(result, [{ json: { first: "{}", count: 1 } }]);
});
