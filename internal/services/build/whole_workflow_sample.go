package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"harness_cli/compile-target/definitions"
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
	casePath, caseDirectory, err := writeBuildSampleCase(run.spec, stage, sampleStubs)
	if caseDirectory != "" {
		defer os.RemoveAll(caseDirectory)
	}
	if err != nil {
		return err
	}
	request := types.NodeRunRequest{
		Directory: program.DirectoryIn(service.settings.ProjectDirectory),
		Arguments: program.TestArguments(casePath),
		Timeout:   pythonBuildRunTimeout,
	}
	if program.Runtime == shared.RuntimePython {
		request.Program = run.productPythonProgram
		request.Environment = service.pythonBuildEnvironment()
	}
	return sampleRunResult(ctx, runner, request, stage)
}

// writeBuildSampleCase writes the whole-workflow sample case of one stage to a fresh temp folder. The returned
// directory is non-empty whenever it was created, so the caller removes it on error too.
func writeBuildSampleCase(spec *designmodels.WorkflowSpec, stage string, sampleStubs bool) (string, string, error) {
	caseDirectory, err := os.MkdirTemp("", "forge-build-sample-")
	if err != nil {
		return "", "", builderrors.NewErrPreparingBuild(err)
	}
	casePath := filepath.Join(caseDirectory, "case-"+stage+".json")
	sampleCase, err := buildSampleCase(spec, stage, sampleStubs)
	if err != nil {
		return "", caseDirectory, builderrors.NewErrPreparingBuild(err)
	}
	caseText, err := json.Marshal(sampleCase)
	if err != nil {
		return "", caseDirectory, builderrors.NewErrPreparingBuild(err)
	}
	if err := os.WriteFile(casePath, caseText, 0o600); err != nil {
		return "", caseDirectory, builderrors.NewErrPreparingBuild(err)
	}
	return casePath, caseDirectory, nil
}

// sampleRunResult turns a failed whole-workflow sample run into the stage-named preflight error.
func sampleRunResult(ctx context.Context, runner types.NodeRunner, request types.NodeRunRequest, stage string) error {
	result, runError := runner.Run(ctx, request)
	if runError != nil {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		return builderrors.NewErrBuildPreflightFailed(stage, "the product did not start: "+runError.Error())
	}
	if result.ExitCode == 0 {
		return nil
	}
	detail := strings.TrimSpace(string(result.Stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(result.Stdout))
	}
	return builderrors.NewErrBuildPreflightFailed(stage, detail)
}

// runnerForProgram picks the program runner for the product's runtime family.
func (service *buildService) runnerForProgram(program shared.ProductProgram) types.NodeRunner {
	if program.Runtime == shared.RuntimePython {
		return service.pythonRunner
	}
	return service.nodeRunner
}

// buildSampleCase builds the shared proof case JSON of one whole-workflow sample run.
func buildSampleCase(spec *designmodels.WorkflowSpec, stage string, sampleStubs bool) (map[string]any, error) {
	connectors := map[string]any{}
	modelAnswers := []any{}
	for _, node := range spec.Nodes {
		sample := sampleOutputForNode(spec, node)
		if node.Kind == designmodels.NodeKindAction && node.Uses != "" {
			connector, operation, ok := definitions.SplitUses(node.Uses)
			if ok {
				connectors[connector+"."+operation] = []any{map[string]any{"returns": sample}}
			}
		}
		if node.Kind == designmodels.NodeKindLLM {
			text, err := json.Marshal(sample)
			if err != nil {
				return nil, err
			}
			modelAnswers = append(modelAnswers, map[string]any{"returns": map[string]any{"text": string(text), "json": sample}})
		}
	}
	return map[string]any{
		"schema_version": 1,
		"id":             "build-sample-" + stage,
		"sample_stubs":   sampleStubs,
		"now":            "2027-01-04T09:00:00Z",
		"answers":        map[string]any{"connectors": connectors, "models": map[string]any{"*": modelAnswers}},
		"expect":         map[string]any{statusKey: "succeeded"},
	}, nil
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
	case jsonTypeObject:
		object := map[string]any{}
		for name, property := range schema.Properties {
			object[name] = sampleValueOfSchema(property, key)
		}
		return object
	case schemaTypeArray:
		if schema.Items == nil {
			return []any{}
		}
		return []any{sampleValueOfSchema(*schema.Items, key)}
	case schemaTypeString:
		return sampleStringOfSchema(schema, key)
	case schemaTypeInteger, schemaTypeNumber:
		return 0
	case schemaTypeBoolean:
		return false
	}
	return nil
}

// sampleStringOfSchema returns the sample text of one string schema, by its format.
func sampleStringOfSchema(schema designmodels.JSONSchemaSubset, key string) string {
	switch schema.Format {
	case formatDateTime:
		return "2027-01-04T09:00:00.000Z"
	case formatDate:
		return "2027-01-04"
	case formatURI:
		return "https://example.com"
	case formatEmail:
		return "person@example.com"
	}
	return "sample-" + key
}
