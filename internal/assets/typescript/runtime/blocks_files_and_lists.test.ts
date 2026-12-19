// blocks_files_and_lists.test.ts checks what cases.json cannot: where file.write writes (sandbox or real path),
// which URLs http.read_each asks for and in what order, and that text.format copies values literally.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { BlockError, runBlock, sandboxFilePath } from "./blocks.ts";
import type { BlockContext } from "./blocks.ts";

function newFolder(): string {
  return mkdtempSync(join(tmpdir(), "forge-block-files-"));
}

function recordingFetch(urls: string[], bodies: string[]): BlockContext["fetchText"] {
  return async (url: string) => {
    urls.push(url);
    const body = bodies.shift();
    if (body === undefined) {
      throw new Error("no answer left");
    }
    return { status: 200, headers: {}, body };
  };
}

test("file.write outside a live run writes into the sandbox and never touches the real path", async () => {
  const stateDirectory = newFolder();
  const realFolder = newFolder();
  const realPath = join(realFolder, "data", "report.md");
  try {
    const output = await runBlock("file.write", { path: realPath }, { text: "# Report\n" }, { nodeId: "save", stateDirectory });

    assert.deepEqual(output, { path: realPath, bytes_written: 9, sandboxed: true });
    assert.equal(existsSync(realPath), false);
    assert.equal(readFileSync(sandboxFilePath({ stateDirectory }, realPath, "save"), "utf8"), "# Report\n");
  } finally {
    rmSync(stateDirectory, { recursive: true, force: true });
    rmSync(realFolder, { recursive: true, force: true });
  }
});

test("file.write with a live mode but no liveFiles flag still writes the sandbox", async () => {
  const projectDirectory = newFolder();
  try {
    const output = await runBlock("file.write", { path: "out/report.md" }, { text: "x" }, { nodeId: "save", stateDirectory: join(projectDirectory, ".forge"), projectDirectory });

    assert.equal((output as any).sandboxed, true);
    assert.equal(existsSync(join(projectDirectory, "out", "report.md")), false);
  } finally {
    rmSync(projectDirectory, { recursive: true, force: true });
  }
});

test("file.write refuses a path with a new line or a NUL", async () => {
  for (const path of ["a\nb.md", "a\rb.md", "a\0b.md"]) {
    await assert.rejects(runBlock("file.write", { path }, { text: "x" }, { nodeId: "save", liveFiles: true }), (error: any) => error.code === "invalid_path");
  }
});

test("file.write removes its temp file when the rename fails", async () => {
  const projectDirectory = newFolder();
  try {
    mkdirSync(join(projectDirectory, "taken"));

    await assert.rejects(runBlock("file.write", { path: "taken" }, { text: "x" }, { nodeId: "save", projectDirectory, liveFiles: true }), (error: any) => error.code === "write_failed");
    assert.deepEqual(readdirSync(projectDirectory), ["taken"]);
  } finally {
    rmSync(projectDirectory, { recursive: true, force: true });
  }
});

test("http.read_each stops when the whole step takes longer than 120 seconds", async () => {
  const urls: string[] = [];
  let seconds = 0;
  const clock = { now: () => new Date(Date.UTC(2026, 0, 1) + (seconds += 100) * 1000) };
  const context: BlockContext = { nodeId: "stories", clock, fetchText: recordingFetch(urls, ["{}", "{}", "{}"]) };

  await assert.rejects(runBlock("http.read_each", { url: "https://example.com/item/{id}", max_items: 5 }, { items: [1, 2, 3, 4] }, context), (error: any) => error.code === "read_limit");
  assert.equal(urls.length, 1);
});

test("http.read_each stops when the answers are larger than 10 MB in total", async () => {
  const urls: string[] = [];
  const bigBody = JSON.stringify("x".repeat(1_900_000));
  const context: BlockContext = { nodeId: "stories", fetchText: recordingFetch(urls, Array(10).fill(bigBody)) };
  const settings = { url: "https://example.com/item/{id}", max_items: 10, max_bytes: 2_000_000 };

  await assert.rejects(runBlock("http.read_each", settings, { items: [0, 1, 2, 3, 4, 5, 6, 7, 8, 9] }, context), (error: any) => error.code === "read_limit");
  assert.equal(urls.length, 6);
});

test("file.write sandbox keeps paths with .. and drive letters inside the sandbox folder", () => {
  const sandboxRoot = join("state", "sandbox", "files");

  const climbing = sandboxFilePath({ stateDirectory: "state" }, "../../etc/passwd", "save");
  const windows = sandboxFilePath({ stateDirectory: "state" }, "C:\\reports\\week.md", "save");

  assert.equal(climbing, join(sandboxRoot, "etc", "passwd"));
  assert.equal(windows, join(sandboxRoot, "reports", "week.md"));
  assert.throws(() => sandboxFilePath({ stateDirectory: "state" }, "/", "save"), (error: any) => error instanceof BlockError && error.code === "invalid_path");
});

test("file.write in a live run overwrites, then appends to, the real file", async () => {
  const projectDirectory = newFolder();
  try {
    const context: BlockContext = { nodeId: "save", stateDirectory: join(projectDirectory, ".forge"), projectDirectory, liveFiles: true };

    await runBlock("file.write", { path: "out/report.md" }, { text: "old text\n" }, context);
    await runBlock("file.write", { path: "out/report.md", mode: "overwrite" }, { text: "one\n" }, context);
    const appended = await runBlock("file.write", { path: "out/report.md", mode: "append" }, { text: "two\n" }, context);

    assert.deepEqual(appended, { path: "out/report.md", bytes_written: 4, sandboxed: false });
    assert.equal(readFileSync(join(projectDirectory, "out", "report.md"), "utf8"), "one\ntwo\n");
    assert.equal(existsSync(join(projectDirectory, ".forge", "sandbox")), false);
  } finally {
    rmSync(projectDirectory, { recursive: true, force: true });
  }
});

test("file.write turns a file system failure into write_failed", async () => {
  const projectDirectory = newFolder();
  try {
    const context: BlockContext = { nodeId: "save", projectDirectory, liveFiles: true };
    await runBlock("file.write", { path: "taken" }, { text: "a file, not a folder" }, context);

    await assert.rejects(runBlock("file.write", { path: "taken/report.md" }, { text: "x" }, context), (error: any) => error.code === "write_failed");
  } finally {
    rmSync(projectDirectory, { recursive: true, force: true });
  }
});

test("http.read_each asks for one encoded URL per item, in item order", async () => {
  const urls: string[] = [];
  const context: BlockContext = { nodeId: "stories", fetchText: recordingFetch(urls, ['{"n":1}', '{"n":2}', '{"n":3}']) };
  const settings = { url: "https://hacker-news.firebaseio.com/v0/item/{id}.json", max_items: 3 };

  const output = await runBlock("http.read_each", settings, { items: [{ id: 30 }, { id: "a/b c" }, 7] }, context);

  assert.deepEqual(output, { items: [{ n: 1 }, { n: 2 }, { n: 3 }] });
  assert.deepEqual(urls, [
    "https://hacker-news.firebaseio.com/v0/item/30.json",
    "https://hacker-news.firebaseio.com/v0/item/a%2Fb%20c.json",
    "https://hacker-news.firebaseio.com/v0/item/7.json",
  ]);
});

test("http.read_each stops at the first failed read and asks for nothing after it", async () => {
  const urls: string[] = [];
  const context: BlockContext = {
    nodeId: "stories",
    fetchText: async (url: string) => {
      urls.push(url);
      return urls.length === 1 ? { status: 404, headers: {}, body: "null" } : { status: 200, headers: {}, body: "{}" };
    },
  };

  await assert.rejects(runBlock("http.read_each", { url: "https://example.com/item/{id}", max_items: 5 }, { items: [1, 2] }, context), (error: any) => error.code === "fetch_failed");
  assert.deepEqual(urls, ["https://example.com/item/1"]);
});

test("text.format copies values literally, even text that looks like a replace pattern", async () => {
  const output = await runBlock("text.format", { item: "{a}|{b}" }, { items: [{ a: "$& $1 $$", b: 1.5 }] }, { nodeId: "format" });

  assert.deepEqual(output, { text: "$& $1 $$|1.5" });
});

test("the hn-digest chain without AI: ids, one read per id, markdown, a sandboxed report file", async () => {
  const stateDirectory = newFolder();
  const answers: Record<string, string> = {
    "https://hacker-news.firebaseio.com/v0/topstories.json": "[8863, 8864, 8865]",
    "https://hacker-news.firebaseio.com/v0/item/8863.json": '{"id":8863,"title":"First","url":"https://a.example","score":10}',
    "https://hacker-news.firebaseio.com/v0/item/8864.json": '{"id":8864,"title":"Second","score":5}',
  };
  const outputs = new Map<string, unknown>();
  const context = (nodeId: string): BlockContext => ({
    nodeId,
    stateDirectory,
    outputs,
    fetchText: async (url: string) => ({ status: 200, headers: {}, body: answers[url] ?? "missing" }),
  });
  try {
    outputs.set("top_ids", await runBlock("http.read", { url: "https://hacker-news.firebaseio.com/v0/topstories.json" }, {}, context("top_ids")));
    outputs.set("stories", await runBlock("http.read_each", { url: "https://hacker-news.firebaseio.com/v0/item/{id}.json", max_items: 2 }, { items: { $node_binding: "top_ids.out.body" } }, context("stories")));
    outputs.set("report", await runBlock("text.format", { item: "- [{title}]({url}) — {score} points", header: "# Top stories\n\n", footer: "\n" }, { items: { $node_binding: "stories.out.items" } }, context("report")));
    const saved = await runBlock("file.write", { path: "/data/report.md" }, { text: { $node_binding: "report.out.text" } }, context("save"));

    assert.equal((saved as any).sandboxed, true);
    assert.equal(
      readFileSync(sandboxFilePath({ stateDirectory }, "/data/report.md", "save"), "utf8"),
      "# Top stories\n\n- [First](https://a.example) — 10 points\n- [Second]() — 5 points\n",
    );
  } finally {
    rmSync(stateDirectory, { recursive: true, force: true });
  }
});
