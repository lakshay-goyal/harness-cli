import { test } from "node:test";
import assert from "node:assert/strict";

import { skipWithoutPackage } from "./fakes/npm_packages.ts";

// TE-10: a test that needs an npm package is skipped without it, and the reason names the command that installs it.
test("a missing npm package gives a skip reason that names make setup", () => {
  const reason = skipWithoutPackage("forge-no-such-package");

  assert.match(String(reason), /forge-no-such-package/);
  assert.match(String(reason), /make setup/);
});

// A module that can be loaded must never skip a test ("node:fs" is always there).
test("a package that is there skips nothing", () => {
  assert.equal(skipWithoutPackage("node:fs"), false);
});
