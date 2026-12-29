import { createRequire } from "node:module";

const requireFromTests = createRequire(import.meta.url);

// skipWithoutPackage returns the `skip` option of a test that needs an npm package: false when it is installed, else
// the reason. A skipped test is reported as NOT RUN, so a fresh checkout without node_modules does not fail.
export function skipWithoutPackage(packageName: string): string | false {
  try {
    requireFromTests.resolve(packageName);
    return false;
  } catch {
    return `the npm package ${packageName} is not installed: run make setup`;
  }
}
