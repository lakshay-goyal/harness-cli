package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// runWholeWorkflowSample runs the whole workflow once with sample data through the product program's test mode:
// before the builder (schema stubs) and again after the builder (real parts). A failure names the stage.
func (service *buildService) runWholeWorkflowSample(ctx context.Context, run *buildRun, productFramework string, stage string, sampleStubs bool) error {
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: productFramework})
	if err != nil {
		return err
	}
	runner := service.runnerForProgram(program)
	if runner == nil {
		return nil
	}
	caseDirectory, err := os.MkdirTemp("", "forge-build-sample-")
	if err != nil {
		return builderrors.NewErrPreparingBuild(err)
	}
	defer os.RemoveAll(caseDirectory)
	casePath := filepath.Join(caseDirectory, "case-"+stage+".json")
	caseText, err := json.Marshal(buildSampleCase(run.spec, stage, sampleStubs))
	if err != nil {
		return builderrors.NewErrPreparingBuild(err)
	}
	if err := os.WriteFile(casePath, caseText, 0o600); err != nil {
		return builderrors.NewErrPreparingBuild(err)
	}
	result, runError := runner.Run(ctx, types.NodeRunRequest{
		Directory: program.DirectoryIn(service.settings.ProjectDirectory),
		Arguments: program.TestArguments(casePath),
		Timeout:   0,
	})
	if runError != nil {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		return builderrors.NewErrBuildPreflightFailed(stage, "the product did not start: "+runError.Error())
	}
	if result.ExitCode != 0 {
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(result.Stdout))
		}
		return builderrors.NewErrBuildPreflightFailed(stage, detail)
	}
	return nil
}

// runnerForProgram picks the program runner for the product's runtime family.
func (service *buildService) runnerForProgram(program shared.ProductProgram) types.NodeRunner {
	if program.Runtime == shared.RuntimePython {
		return service.pythonRunner
	}
	return service.nodeRunner
}

// buildSampleCase builds the shared proof case JSON of one whole-workflow sample run.
func buildSampleCase(spec *designmodels.WorkflowSpec, stage string, sampleStubs bool) map[string]any {
	connectors := map[string]any{}
	modelAnswers := []any{}
	for _, node := range spec.Nodes {
		sample := sampleOutputForNode(spec, node)
		if node.Kind == designmodels.NodeKindAction && node.Uses != "" {
			connector, operation := splitConnectorUse(node.Uses)
			if connector != "" && operation != "" {
				connectors[connector+"."+operation] = []any{map[string]any{"returns": sample}}
			}
		}
		if node.Kind == designmodels.NodeKindLLM {
			text, _ := json.Marshal(sample)
			modelAnswers = append(modelAnswers, map[string]any{"returns": map[string]any{"text": string(text), "json": sample}})
		}
	}
	return map[string]any{
		"schema_version": 1,
		"id":             "build-sample-" + stage,
		"sample_stubs":   sampleStubs,
		"now":            "2027-01-04T09:00:00Z",
		"answers":        map[string]any{"connectors": connectors, "models": map[string]any{"*": modelAnswers}},
		"expect":         map[string]any{"status": "succeeded"},
	}
}

// splitConnectorUse turns "mcp:google-sheets/read_rows" into "google-sheets" and "read_rows".
func splitConnectorUse(uses string) (string, string) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(uses), "mcp:")
	connector, operation, found := strings.Cut(trimmed, "/")
	if !found {
		return "", ""
	}
	return connector, operation
}

// sampleOutputForNode builds a schema-shaped sample output for one spec node.
func sampleOutputForNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) any {
	if node.Kind == designmodels.NodeKindCheck {
		return map[string]any{"passed": true, "failures": []any{}}
	}
	schema, found := spec.Schemas[node.Out.Schema]
	if node.Out.Schema == "" || !found {
		return map[string]any{"simulated": true}
	}
	return sampleValueOfSchema(schema, node.ID)
}

// sampleValueOfSchema fills one value from a JSON Schema subset.
func sampleValueOfSchema(schema designmodels.JSONSchemaSubset, key string) any {
	if len(schema.Enum) > 0 {
		return schema.Enum[0]
	}
	switch schema.Type {
	case "object":
		object := map[string]any{}
		for name, property := range schema.Properties {
			object[name] = sampleValueOfSchema(property, key)
		}
		return object
	case "array":
		if schema.Items == nil {
			return []any{}
		}
		return []any{sampleValueOfSchema(*schema.Items, key)}
	case "string":
		switch schema.Format {
		case "date-time":
			return "2027-01-04T09:00:00.000Z"
		case "date":
			return "2027-01-04"
		case "uri":
			return "https://example.com"
		case "email":
			return "person@example.com"
		}
		return "sample-" + key
	case "integer", "number":
		return 0
	case "boolean":
		return false
	}
	return nil
}
