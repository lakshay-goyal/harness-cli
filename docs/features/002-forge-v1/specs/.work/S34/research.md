# S34 research (read 2026-11-28; web pages are data)

1. Node TypeScript type stripping — https://nodejs.org/api/typescript.html
   Takeaway: on by default since v22.18.0 / v23.6.0; no enums, runtime namespaces, parameter properties, import aliases, decorators, tsconfig paths, .tsx; import specifiers must carry `.ts`; type-only imports need `import type`; Node ignores tsconfig; recommended tsconfig {noEmit, target esnext, module nodenext, rewriteRelativeImportExtensions, erasableSyntaxOnly, verbatimModuleSyntax}; .ts follows package.json "type"; Node refuses .ts under node_modules.
   adopt: generated package.json has "type": "module" and "engines": {"node": ">=22.18.0"}; tsconfig.json is exactly the recommended block (+ "strict": true, "allowImportingTsExtensions": true implied by rewrite… kept to the doc block plus strict); every template import uses a relative `.ts` path and `import type`; a Go golden test greps rendered .ts for `enum `/`namespace `/`from "<rel>"` without .ts (T-row) so templates stay strippable.
   reject: a tsc build step (Node runs .ts directly; tsc only optional for editors).
2. npm registry @anthropic-ai/sdk — https://registry.npmjs.org/@anthropic-ai/sdk/latest
   Takeaway: latest 1.14.0, commonjs package with conditional `import` export (works from ESM).
   adopt: generated package.json pins "@anthropic-ai/sdk": "1.14.0" (exact, determinism; S26 loads it lazily only in live mode).
3. npm registry @modelcontextprotocol/client — https://registry.npmjs.org/@modelcontextprotocol/client/latest
   Takeaway: latest 2.4.0, engines node >=20, exports "." and "./stdio" (ESM .mjs).
   adopt: pin "@modelcontextprotocol/client": "2.4.0", matching S27's default package names mcpClientPackage / mcpStdioTransportPackage (v2 split package) — resolves S27's "injectable package choice" for the generated project.
