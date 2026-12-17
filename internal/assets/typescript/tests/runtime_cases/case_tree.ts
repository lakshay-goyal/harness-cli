// case_tree.ts builds a small copy of a generated product from the files under internal/assets, so the runtime
// cases run against the real code that a product carries, without an install and without Go:
//   <tree>/src/runtime   a copy of internal/assets/typescript/runtime (without its tests)
//   <tree>/src/forge     a copy of internal/assets/typescript/project/src/forge (without its tests)
//   <tree>/src/schemas.ts  what forge compile writes from schemas.ts.tmpl: here the schemas of the case
// The product's own files import "../runtime/..." and "../schemas.ts", which only exist in such a tree.

import { cpSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const typescriptAssets = fileURLToPath(new URL("../../", import.meta.url));

// buildProductTree writes the tree into destination, with the given schemas.
export function buildProductTree(destination: string, schemas: Record<string, unknown>): void {
  const withoutTests = (source: string): boolean => !source.endsWith(".test.ts");
  mkdirSync(join(destination, "src"), { recursive: true });
  cpSync(join(typescriptAssets, "runtime"), join(destination, "src", "runtime"), { recursive: true, filter: withoutTests });
  cpSync(join(typescriptAssets, "project", "src", "forge"), join(destination, "src", "forge"), { recursive: true, filter: withoutTests });
  const schemasText = `export const schemas: Record<string, Record<string, unknown>> = ${JSON.stringify(schemas)};\n`;
  writeFileSync(join(destination, "src", "schemas.ts"), schemasText);
  writeFileSync(join(destination, "package.json"), '{ "type": "module" }\n');
}
