# S14 research (read 2026-11-28)
1. https://platform.claude.com/docs/en/agents-and-tools/agent-skills/overview — progressive disclosure: level 1 = front-matter name+description only (~100 tokens each, always loaded); level 2 = body read only when triggered; description must say what AND when; name ≤ 64 chars lowercase/digits/hyphens; description non-empty ≤ 1024 chars, no XML tags.
   adopt: summaries carry id/version/title/description/keywords only; body loaded by FindRecipe; description ≤ 1024 and no `<`/`>`; id segments lowercase+digits+hyphens, ≤ 64 chars total. reject: Claude-reads-file-itself model (Forge loads in Go and hands text to the interviewer).
2. https://pkg.go.dev/embed — directory embeds skip files starting with `.`/`_`; forward slashes always. io/fs WalkDir walks in lexical order.
   adopt: recipe files named `RECIPE.md` (never `_`/`.`), discovery by WalkDir (no hand-kept list, like 05-architecture §3.8), results sorted by id anyway.
3. https://go.dev/ref/mod (go.sum) — lock entries pin module+version+`h1:` content hash; a mismatch is a hard security error, never a silent overwrite.
   adopt: LockedItem hash = `sha256:<hex>` of the exact RECIPE.md bytes; re-pinning an id at another version or hash is a conflict (exit 4), never a silent replace. reject: base64 h1 format (hex is easier to read and diff).
