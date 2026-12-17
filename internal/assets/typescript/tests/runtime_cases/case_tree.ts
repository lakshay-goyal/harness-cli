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

// buildProductTree writes the tree into destination, with the given schemas. When
// FORGE_RENDERED_TYPESCRIPT_PRODUCT names a compiled product, its rendered runtime and forge files are used instead
// of the source assets, so the shared cases run against what forge compile really wrote.
export function buildProductTree(destination: string, schemas: Record<string, unknown>): void {
  const withoutTests = (source: string): boolean => !source.endsWith(".test.ts");
  const renderedProduct = process.env.FORGE_RENDERED_TYPESCRIPT_PRODUCT;
  mkdirSync(join(destination, "src"), { recursive: true });
  if (renderedProduct !== undefined && renderedProduct !== "") {
    cpSync(join(renderedProduct, "src", "runtime"), join(destination, "src", "runtime"), { recursive: true, filter: withoutTests });
    cpSync(join(renderedProduct, "src", "forge"), join(destination, "src", "forge"), { recursive: true, filter: withoutTests });
  } else {
    cpSync(join(typescriptAssets, "runtime"), join(destination, "src", "runtime"), { recursive: true, filter: withoutTests });
    cpSync(join(typescriptAssets, "project", "src", "forge"), join(destination, "src", "forge"), { recursive: true, filter: withoutTests });
  }
  const schemasText = `export const schemas: Record<string, Record<string, unknown>> = ${JSON.stringify(schemas)};\n`;
  writeFileSync(join(destination, "src", "schemas.ts"), schemasText);
  writeFileSync(join(destination, "package.json"), '{ "type": "module" }\n');
}
