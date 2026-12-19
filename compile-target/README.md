# Compile targets

This folder holds all of Forge's compile-target code in one place. A compile target turns a workflow
`spec.yaml` into a runnable or importable project for one framework or service.

The folder is named `compile-target` (with a hyphen) because Go rejects spaces in package import paths.

## Layout

```text
compile-target/
├── compile_service.go         forge compile: target lookup, spec/intent load, load check, logging
├── compile_service_guards.go  node version guard, --out guard, compile-check output evaluation
├── template_renderer.go       shared template discovery/rendering and RenderedFile
├── rendered_files.go          shared collision guard, kept LLM files, atomic write, CompileResult
├── framework.go               exports/<framework> paths and framework routing helpers
├── definitions/               spec-to-definition mapping shared by TypeScript, Python and Agent SDK
│   ├── definitions.go         node definitions, trigger time zone, ordering, prompt stubs, retries
│   ├── schemas.go             JSON-schema and TypeScript type mapping
│   └── project_data.go        project/node template data and connectors.example.json
├── typescript/                --target typescript (default)
├── n8n/                       --target n8n
├── agent-sdk/                 --target agent-sdk
└── python/                    --target python, crewai and langgraph (one family target)
```

## Targets

| Target name | Go package | Folder | Output | Embedded assets |
|---|---|---|---|---|
| `typescript` | `compile-target/typescript` | `typescript/` | TypeScript project in the project root or `--out` | `internal/assets/typescript/{project,nodes,runtime}` |
| `n8n` | `compile-target/n8n` | `n8n/` | `n8n/workflow.json`, `n8n/workflow.mock.json`, `n8n/compile-report.json`, `n8n/forge_workflow.json` (the framework and the spec hash; n8n never imports it) | `internal/assets/n8n/node_types.json` |
| `agent-sdk` | `compile-target/agent-sdk` | `agent-sdk/` | Claude Agent SDK project | `internal/assets/agentsdk/project` |
| `python` | `compile-target/python` | `python/` | Python export with sequential orchestrator | `internal/assets/python/project/common` + `python` |
| `crewai` | `compile-target/python` | `python/` | Python export with CrewAI orchestrator | `internal/assets/python/project/common` + `crewai` |
| `langgraph` | `compile-target/python` | `python/` | Python export with LangGraph orchestrator | `internal/assets/python/project/common` + `langgraph` |

Assets stay in `internal/assets/` because `//go:embed` files must live inside the package that embeds them.
The build service in `internal/services/build/` still runs the build pipeline, writes node bodies, generates
and runs tests, and handles framework exports; it calls the compile targets through `compiletarget.CompileService`.

## What every target refuses

- An `on_fail` text on any node that is not blank, `stop` or `route(<node id>)`. The runtimes could only ignore it.
- A node id longer than 100 characters (`definitions.MaxNodeIDLength`), because ids become parts of file names.
- A schema name that is not a type name such as `NewsItem`, and the name `Record`, which the generated TypeScript uses
  itself. A name that arrives in a design, an update or an adoption is corrected before lint (`digest` becomes
  `Digest`, `record` becomes `RecordData`), and the user reads one line about it. A picked or signed spec is never changed.

These three refusals are errors only for a spec with a `target`. For an older spec without one they are warnings (D59):
the build still builds it, as it did before slice 8, and lint, build, verify and update show the text of each warning.
Everything that was refused before slice 8 stays an error for both kinds of spec.

`forge adopt` also turns the plain text answer of an llm node into an object with the required field `text`, because an
llm node must answer with an object.

The correction changes only the fields that hold a schema name. An llm prompt or a `verify.assert` that mentions the old
name in a sentence keeps it: no code reads a schema name out of these texts, and changing prose could change its meaning.

## Adding a target

1. Add a package under `compile-target/<target>/` with a constructor returning `compiletarget.CompileTarget`
   and two methods. `CheckSpec` lists every part of a design the target cannot build; it writes nothing and starts
   nothing. `Compile` calls the same checks first. Lint rule L0-17 calls `CheckSpec`, so a design that passes lint is
   never refused by the build: a new refusal belongs in `CheckSpec`, never only in `Compile`. A build refusal that
   `CheckSpec` did not report is shown as a Forge bug (`build_check_missed_refusal`, exit 1).
   `CompileService.CheckSpecForFramework` is what lint calls: it lists the spec rules first (`SpecService.CheckSpec`),
   then the target's problems, then those of the TypeScript target, because the build always compiles TypeScript first.
2. Add its embedded assets under `internal/assets/` with a `//go:embed` file.
3. Register the constructor in `newCompileTargets` in `internal/app/app.go`.
4. Add the target name constant to `internal/models/buildmodels/compile.go` if it is a new name.
5. Add tests under `tests/internal/services/build/` (or a new `tests/compile-target/<target>/` package) and
   update this table.
