package simulate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The three product check levels of S02 step 7. A level that could not run says not checked with its reason and is
// never passed.
const (
	ProductCheckPassed       = "passed"
	ProductCheckFailed       = "failed"
	ProductCheckNotChecked   = "not_checked"
	ProductCheckLevel1Name   = "level 1 rules"
	ProductCheckLevel2Name   = "level 2 loads"
	ProductCheckLevel3Name   = "level 3 runs"
	ProductCheckNotCheckedAt = "not checked: "
)

// ProductCheckLevelResult is the result of one product check level.
type ProductCheckLevelResult = verifymodels.ProductCheckLevelResult

// ProductCheckReport is the three check levels of one product plus the proof sheet of level 3 when it ran.
type ProductCheckReport struct {
	Framework        string
	Levels           []ProductCheckLevelResult
	Proof            *verifymodels.ProofSheet
	SharedBlockCases string
}

// Passed reports whether all three levels passed. A not-checked level never passes.
func (report ProductCheckReport) Passed() bool {
	if len(report.Levels) != 3 {
		return false
	}
	for _, level := range report.Levels {
		if level.Status != ProductCheckPassed {
			return false
		}
	}
	if report.SharedBlockCases != "" && !strings.HasPrefix(report.SharedBlockCases, ProductCheckPassed+":") {
		return false
	}
	return true
}

// Level returns one check level's result.
func (report ProductCheckReport) Level(level int) ProductCheckLevelResult {
	for _, result := range report.Levels {
		if result.Level == level {
			return result
		}
	}
	return ProductCheckLevelResult{Level: level}
}

// UnavailableError returns ErrProductCheckUnavailable when any level could not run and is not checked.
func (report ProductCheckReport) UnavailableError() error {
	for _, level := range report.Levels {
		if level.Status == ProductCheckNotChecked {
			return builderrors.NewErrProductCheckUnavailableForLevel(level.Level, level.Detail)
		}
	}
	if report.SharedBlockCases != "" && !strings.HasPrefix(report.SharedBlockCases, ProductCheckPassed+":") {
		if strings.HasPrefix(strings.ToLower(report.SharedBlockCases), "not checked") {
			return builderrors.NewErrProductCheckUnavailableForLevel(3, report.SharedBlockCases)
		}
	}
	return nil
}

// Summary returns the compact product check record attached to a proof sheet.
func (report ProductCheckReport) Summary() *verifymodels.ProductCheckSummary {
	levels := append([]ProductCheckLevelResult{}, report.Levels...)
	return &verifymodels.ProductCheckSummary{Framework: report.Framework, Levels: levels, SharedBlockCases: report.SharedBlockCases}
}

// ProductCheckRequest is everything CheckProduct needs to check one built product.
type ProductCheckRequest struct {
	Framework        string
	Store            types.FileStore
	Folder           string // relative to the store root; "" uses the framework's delivery folder
	Spec             *designmodels.WorkflowSpec
	SpecHash         string
	NodeRunner       types.NodeRunner
	ProjectDirectory string // absolute project folder; "" uses Store.RootDirectory()
	PythonProgram    string // Python program for the python family; "" uses python3
	Intent           *intakemodels.IntentContract
	Timeout          time.Duration
	N8nContainer     types.N8nContainerRunner
	ProofRunner      ProductRunner // optional test runner; nil uses the real product --proof runner
	// SkipProof stops after levels 1 and 2; the pipeline already runs the S06 proof sheet as level 3.
	SkipProof bool
}

// CheckProduct runs the three check levels of S02 step 7 for one framework. A level that cannot run says
// "not checked: <reason>" and is never passed. Real failures (bad rules, failed --check, failed proof row) mark the
// level failed; n8n returns ErrN8nImportFailed from its shared check.
func CheckProduct(ctx context.Context, request ProductCheckRequest) (ProductCheckReport, error) {
	framework := strings.ToLower(strings.TrimSpace(request.Framework))
	if !productCheckFrameworkKnown(framework) {
		return ProductCheckReport{Framework: framework}, builderrors.NewErrProductCheckUnavailable("unknown framework " + request.Framework)
	}
	if framework == frameworkN8nName {
		return checkN8nProductAtThreeLevels(ctx, request)
	}
	report := ProductCheckReport{Framework: framework, Levels: []ProductCheckLevelResult{}}
	report.Levels = append(report.Levels, checkProductRulesLevel(request, framework))
	loads := checkProductLoadsLevel(ctx, request, framework)
	report.Levels = append(report.Levels, loads)
	if loads.Status != ProductCheckPassed {
		if request.SkipProof {
			return report, nil
		}
		report.Levels = append(report.Levels, ProductCheckLevelResult{
			Level: 3, Name: ProductCheckLevel3Name, Status: ProductCheckNotChecked,
			Detail: ProductCheckNotCheckedAt + "level 2 did not pass",
		})
		return report, nil
	}
	if request.SkipProof {
		return report, nil
	}
	runs, proof, err := checkProductRunsLevel(ctx, request, framework)
	if err != nil {
		return report, err
	}
	report.Proof = proof
	report.Levels = append(report.Levels, runs)
	return report, nil
}

// productCheckFrameworkKnown reports whether framework is one of the six choices.
func productCheckFrameworkKnown(framework string) bool {
	for _, known := range intakemodels.FrameworkOptions() {
		if known == framework {
			return true
		}
	}
	return false
}

// checkN8nProductAtThreeLevels wraps the existing n8n product check in the same result shape.
func checkN8nProductAtThreeLevels(ctx context.Context, request ProductCheckRequest) (ProductCheckReport, error) {
	folder := request.Folder
	if strings.TrimSpace(folder) == "" {
		folder = "exports/n8n"
	}
	n8nReport, err := CheckN8nProduct(ctx, request.Store, folder, request.N8nContainer, request.SpecHash)
	report := ProductCheckReport{Framework: frameworkN8nName, Levels: []ProductCheckLevelResult{}, SharedBlockCases: n8nReport.SharedBlockCases}
	for _, level := range n8nReport.Levels {
		status := ProductCheckNotChecked
		switch level.Status {
		case N8nCheckPassed:
			status = ProductCheckPassed
		case N8nCheckFailed:
			status = ProductCheckFailed
		}
		detail := level.Detail
		if status == ProductCheckNotChecked && detail != "" && !strings.HasPrefix(strings.ToLower(detail), "not checked:") {
			detail = ProductCheckNotCheckedAt + detail
		}
		report.Levels = append(report.Levels, ProductCheckLevelResult{Level: level.Level, Name: level.Name, Status: status, Detail: detail})
	}
	names := map[int]string{1: ProductCheckLevel1Name, 2: "level 2 import", 3: N8nCheckLevelRunName}
	for level := 1; level <= 3; level++ {
		if found := report.Level(level); found.Status == "" {
			report.Levels = append(report.Levels, ProductCheckLevelResult{Level: level, Name: names[level], Status: ProductCheckNotChecked, Detail: ProductCheckNotCheckedAt + "the n8n check did not reach this level"})
		}
	}
	sortProductCheckLevels(report.Levels)
	return report, err
}

// sortProductCheckLevels puts the levels in 1, 2, 3 order.
func sortProductCheckLevels(levels []ProductCheckLevelResult) {
	for left := 0; left < len(levels); left++ {
		for right := left + 1; right < len(levels); right++ {
			if levels[right].Level < levels[left].Level {
				levels[left], levels[right] = levels[right], levels[left]
			}
		}
	}
}

// checkProductRulesLevel runs level 1: spec settings/bindings, the framework detector, no secret values, no
// placeholder settings and no raw bindings.
func checkProductRulesLevel(request ProductCheckRequest, framework string) ProductCheckLevelResult {
	level := ProductCheckLevelResult{Level: 1, Name: ProductCheckLevel1Name}
	problems := productSpecProblems(request, framework)
	problems = append(problems, productFilesProblems(request, framework)...)
	if len(problems) > 0 {
		level.Status = ProductCheckFailed
		level.Detail = strings.Join(problems, "; ")
		return level
	}
	level.Status = ProductCheckPassed
	level.Detail = "rules passed: settings, bindings, no secrets, framework detector " + framework
	return level
}

// productSpecProblems checks the spec target and block settings/bindings against the framework.
func productSpecProblems(request ProductCheckRequest, framework string) []string {
	if request.Spec == nil {
		return []string{"there is no spec to check settings and bindings against"}
	}
	problems := []string{}
	if request.Spec.Target != nil && strings.TrimSpace(request.Spec.Target.Framework) != "" && request.Spec.Target.Framework != framework {
		problems = append(problems, "the spec target is "+request.Spec.Target.Framework+", not "+framework)
	}
	for _, problem := range definitions.BlockProblems(request.Spec, framework) {
		problems = append(problems, problem.Path+": "+problem.Refusal.Error())
	}
	return problems
}

// productFilesProblems checks the spec hash, framework detector and product files.
func productFilesProblems(request ProductCheckRequest, framework string) []string {
	problems := []string{}
	if strings.TrimSpace(request.SpecHash) == "" {
		problems = append(problems, "there is no current spec hash")
	}
	folder := productCheckFolder(request, framework)
	if request.Store == nil {
		return append(problems, "no product file store is available")
	}
	detection := compiletarget.DetectFramework(request.Store, folder, request.SpecHash)
	if detection.Framework != framework {
		reasons := strings.Join(detection.Reasons, "; ")
		if reasons == "" {
			reasons = "the product does not look like " + framework
		}
		problems = append(problems, "framework detector: "+reasons)
	}
	return append(problems, productFileProblems(request.Store, folder, framework)...)
}

// productCheckFolder returns the product folder inside the store.
func productCheckFolder(request ProductCheckRequest, framework string) string {
	if strings.TrimSpace(request.Folder) != "" {
		return request.Folder
	}
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err != nil || program.Directory == "" {
		return "."
	}
	return program.Directory
}

// productFileProblems scans the product files for secrets, placeholders and raw binding text.
func productFileProblems(store types.FileStore, folder string, framework string) []string {
	files, err := listProductFiles(store, folder)
	if err != nil {
		return []string{"cannot list the product files: " + err.Error()}
	}
	scanner := shared.NewSecretScanner()
	problems := []string{}
	for _, filePath := range files {
		if productFileSkipped(filePath) {
			continue
		}
		content, readErr := store.ReadFile(filePath)
		if readErr != nil {
			problems = append(problems, filePath+": cannot read: "+readErr.Error())
			continue
		}
		text := string(content)
		if problem := productFileSecretProblem(filePath, text, scanner); problem != "" {
			problems = append(problems, problem)
		}
		if marker := productPlaceholderMarker(text); marker != "" {
			problems = append(problems, filePath+" holds a placeholder ("+marker+")")
		}
		if framework != frameworkN8nName && productWorkflowDefinitionFile(filePath) && strings.Contains(text, "{{") {
			problems = append(problems, filePath+" holds a raw {{ binding")
		}
	}
	return problems
}

// productFileSecretProblem scans one file for literal secrets and describes the first one, or returns "" for none.
func productFileSecretProblem(filePath string, text string, scanner types.SecretScanner) string {
	for _, match := range scanner.FindLiteralSecrets(text) {
		if productAssignmentAllowed(filePath, text, match, scanner) {
			continue
		}
		value := text[match.Start:match.End]
		looksLikeCode := strings.ContainsAny(value, "()[]{}") && !strings.ContainsAny(value, "-_")
		if looksLikeCode && !shared.IsQuotedLiteral(text, match) {
			continue
		}
		return secretProblem(filePath, match.Rule, text, match.Start)
	}
	if !strings.HasSuffix(filePath, ".json") {
		return ""
	}
	if offset, found := findKnownKeyInJSON(text); found {
		return secretProblem(filePath, knownKeyTextRule, text, offset)
	}
	return ""
}

// productAssignmentAllowed reports whether a match is only a name next to a word such as "token". Forge's own runtime
// source files legitimately hold variable names such as apiKey, so the assignment rule is skipped there. The code of a
// step may read a token by its name, as the design rule L0-05 allows (SI-4).
func productAssignmentAllowed(filePath string, text string, match sharedmodels.SecretMatch, scanner types.SecretScanner) bool {
	if match.Rule != sharedmodels.SecretRuleCredentialAssignment {
		return false
	}
	if productRuntimeFile(filePath) {
		return true
	}
	value := text[match.Start:match.End]
	return productStepCodeFile(filePath) && shared.ReadsValueInCode(text, match) && shared.FindKnownKeyRule(value, scanner) == ""
}

// secretProblem says which file holds a secret-like value, by which rule and on which line. It never repeats the value.
func secretProblem(fileName string, rule string, text string, offset int) string {
	line := strings.Count(text[:offset], "\n") + 1
	return fmt.Sprintf("%s holds a secret-like value (rule %s, line %d)", fileName, rule, line)
}

// productStepCodeFile reports whether a file holds the code of the steps: the file of one step, or a workflow file that
// repeats that code as a setting.
func productStepCodeFile(filePath string) bool {
	switch path.Base(filePath) {
	case "node.ts", compiletarget.ForgeWorkflowFile, "workflow.json", "workflow.mock.json":
		return true
	}
	return strings.HasSuffix(filePath, "_body.py")
}

// productRuntimeFile reports whether a file is Forge's generated runtime library or entry wrapper, not workflow
// content. Generated entry files such as orchestrator.py legitimately name variables like api_key.
func productRuntimeFile(filePath string) bool {
	switch path.Base(filePath) {
	case "orchestrator.py", "main.py", "main.ts":
		return true
	}
	for _, segment := range strings.Split(path.Clean(filePath), "/") {
		if segment == "runtime" || segment == "forge" || segment == "forge_runtime" {
			return true
		}
	}
	return false
}

// listProductFiles walks every file below folder.
func listProductFiles(store types.FileStore, folder string) ([]string, error) {
	lister, ok := store.(interface {
		ListFiles(string) ([]string, error)
		ListDirectories(string) ([]string, error)
	})
	if !ok {
		files, err := store.ListFiles(folder)
		return files, err
	}
	root := folder
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	result := []string{}
	var walk func(string) error
	walk = func(directory string) error {
		files, err := lister.ListFiles(directory)
		if err != nil {
			return err
		}
		result = append(result, files...)
		directories, err := lister.ListDirectories(directory)
		if err != nil {
			return err
		}
		for _, child := range directories {
			if productFolderSkipped(child) {
				continue
			}
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root); err != nil {
		return nil, err
	}
	return result, nil
}

// productFolderSkipped skips installed packages, environments, framework storage and Forge's own metadata folder
// (.forge state, research, profiles, logs and audit files are not product files).
func productFolderSkipped(folder string) bool {
	cleaned := path.Clean(folder)
	for _, segment := range strings.Split(cleaned, "/") {
		switch segment {
		case "node_modules", ".venv", ".crewai", "__pycache__", ".git", ".forge":
			return true
		}
	}
	return false
}

// productFileSkipped skips lock files, generated package locks whose hashes are not secrets, and a symlinked
// dependency/env folder that ListFiles reports as one entry instead of walking it.
func productFileSkipped(filePath string) bool {
	if productFolderSkipped(filePath) {
		return true
	}
	base := path.Base(filePath)
	return base == "package-lock.json" || strings.HasSuffix(base, ".pyc")
}

var productPlaceholderMarkers = []string{
	"TODO:", "Use the Forge prompt ", "// Forge: write the ", "is not implemented in n8n yet", "Write the prompt for ",
}

// productPlaceholderMarker returns the placeholder marker found in text, or "".
func productPlaceholderMarker(text string) string {
	for _, marker := range productPlaceholderMarkers {
		if strings.Contains(text, marker) {
			return marker
		}
	}
	return ""
}

// productWorkflowDefinitionFile reports whether a file holds node settings that must have runtime bindings only.
func productWorkflowDefinitionFile(filePath string) bool {
	base := path.Base(filePath)
	return base == "workflow.ts" || base == "forge_workflow.json" || base == "package.json"
}

// checkProductLoadsLevel runs level 2: pinned packages installed and --check passes with framework_available true.
func checkProductLoadsLevel(ctx context.Context, request ProductCheckRequest, framework string) ProductCheckLevelResult {
	level := ProductCheckLevelResult{Level: 2, Name: ProductCheckLevel2Name}
	if request.NodeRunner == nil {
		level.Status = ProductCheckNotChecked
		level.Detail = ProductCheckNotCheckedAt + "no process runner is available to run --check"
		return level
	}
	directory := productCheckDirectory(request, framework)
	if directory == "" {
		level.Status = ProductCheckNotChecked
		level.Detail = ProductCheckNotCheckedAt + "the product folder is not on disk, so --check cannot run"
		return level
	}
	arguments, program := productCheckCommand(request, framework)
	result, err := request.NodeRunner.Run(ctx, types.NodeRunRequest{
		Program: program, Directory: directory, Arguments: arguments, Timeout: productCheckTimeout(request.Timeout),
	})
	if err != nil {
		return productCheckStartFailure(ctx, level, err)
	}
	return productCheckResultLevel(request, framework, level, result)
}

// productCheckCommand returns the --check arguments and program for one framework.
func productCheckCommand(request ProductCheckRequest, framework string) ([]string, string) {
	if !intake.IsPythonFamilyFramework(framework) {
		return []string{"src/main.ts", "--check"}, ""
	}
	program := strings.TrimSpace(request.PythonProgram)
	if program == "" {
		program = pythonProgramName
	}
	return []string{"main.py", "--check"}, program
}

// productCheckTimeout returns the --check timeout, 60 seconds by default.
func productCheckTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return 60 * time.Second
	}
	return timeout
}

// productCheckStartFailure turns a failed --check start into a failed or not-checked level.
func productCheckStartFailure(ctx context.Context, level ProductCheckLevelResult, err error) ProductCheckLevelResult {
	if ctx.Err() != nil {
		level.Status = ProductCheckFailed
		level.Detail = ctx.Err().Error()
		return level
	}
	level.Status = ProductCheckNotChecked
	level.Detail = ProductCheckNotCheckedAt + "the --check program could not start: " + err.Error()
	return level
}

// productCheckResultLevel interprets the process result of one --check run.
func productCheckResultLevel(request ProductCheckRequest, framework string, level ProductCheckLevelResult,
	result types.NodeRunResult) ProductCheckLevelResult {
	if result.ExitCode != 0 || len(result.Stdout) == 0 {
		level.Status = ProductCheckFailed
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = fmt.Sprintf("--check exited %d", result.ExitCode)
		}
		level.Detail = detail
		return level
	}
	line, parseErr := parseProductCheckLine(result.Stdout)
	if parseErr != nil {
		level.Status = ProductCheckFailed
		level.Detail = parseErr.Error()
		return level
	}
	if problem := productCheckLineProblem(request, framework, line); problem != "" {
		level.Status = ProductCheckFailed
		level.Detail = problem
		return level
	}
	if status, detail := productFrameworkAvailability(request, framework, line); status != "" {
		level.Status = status
		level.Detail = detail
		return level
	}
	level.Status = ProductCheckPassed
	level.Detail = "pinned packages installed and --check passed with framework_available true"
	return level
}

// productCheckDirectory returns the absolute product folder for a process run, or "" when only a memory store exists.
func productCheckDirectory(request ProductCheckRequest, framework string) string {
	base := strings.TrimSpace(request.ProjectDirectory)
	if base == "" && request.Store != nil {
		root := request.Store.RootDirectory()
		if root != "" && !strings.HasPrefix(root, "memory://") {
			base = root
		}
	}
	if base == "" {
		return ""
	}
	folder := productCheckFolder(request, framework)
	if folder == "." || folder == "" {
		return base
	}
	return path.Join(base, folder)
}

// productCheckLine is the JSON line `--check` prints.
type productCheckLine struct {
	OK                 bool   `json:"ok"`
	Check              string `json:"check"`
	Framework          string `json:"framework"`
	Nodes              int    `json:"nodes"`
	SpecHash           string `json:"spec_hash"`
	FrameworkAvailable *bool  `json:"framework_available"`
	FrameworkVersion   string `json:"framework_version"`
}

// parseProductCheckLine decodes the first non-blank line of --check output.
func parseProductCheckLine(stdout []byte) (productCheckLine, error) {
	for _, rawLine := range strings.Split(string(stdout), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		var parsed productCheckLine
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			return productCheckLine{}, errors.New("the check line is not JSON: " + err.Error())
		}
		return parsed, nil
	}
	return productCheckLine{}, errors.New("the check printed no line")
}

// productCheckLineProblem validates the complete --check line contract. Node frameworks print {ok,nodes,spec_hash}
// and report package availability here through the Agent SDK package check; the Python family also prints
// framework and framework_available, which are required exactly.
func productCheckLineProblem(request ProductCheckRequest, framework string, line productCheckLine) string {
	expectedNodes := 0
	if request.Spec != nil {
		expectedNodes = len(request.Spec.Nodes)
	}
	if strings.TrimSpace(request.SpecHash) == "" {
		return "there is no current spec hash to compare the check line with"
	}
	if problem := productCheckLineStatusProblem(framework, line); problem != "" {
		return problem
	}
	if problem := productCheckLineNameProblem(framework, line); problem != "" {
		return problem
	}
	if problem := productCheckLineNodeProblem(line, expectedNodes); problem != "" {
		return problem
	}
	if problem := productCheckLineHashProblem(line, request.SpecHash); problem != "" {
		return problem
	}
	if line.FrameworkAvailable == nil {
		return "the check line must report framework_available"
	}
	return ""
}

// productCheckLineStatusProblem checks the ok/check fields of a --check line.
func productCheckLineStatusProblem(framework string, line productCheckLine) string {
	if intake.IsPythonFamilyFramework(framework) {
		if line.Check != "ok" {
			return "the check line did not say check ok"
		}
		return ""
	}
	if !line.OK {
		return "the check line did not say ok"
	}
	return ""
}

// productCheckLineNameProblem checks that the line names the expected framework.
func productCheckLineNameProblem(framework string, line productCheckLine) string {
	if strings.TrimSpace(line.Framework) == "" || line.Framework != framework {
		return "the check line must name framework " + framework
	}
	return ""
}

// productCheckLineNodeProblem checks the reported node count.
func productCheckLineNodeProblem(line productCheckLine, expectedNodes int) string {
	if line.Nodes <= 0 || (expectedNodes > 0 && line.Nodes != expectedNodes) {
		return fmt.Sprintf("the check line reports %d nodes, expected %d", line.Nodes, expectedNodes)
	}
	return ""
}

// productCheckLineHashProblem checks that the line names the current spec hash.
func productCheckLineHashProblem(line productCheckLine, specHash string) string {
	if strings.TrimSpace(line.SpecHash) == "" || line.SpecHash != specHash {
		return "the check line must name the current spec hash"
	}
	return ""
}

// productFrameworkAvailability checks the framework package and returns a not-checked status when it cannot run.
func productFrameworkAvailability(request ProductCheckRequest, framework string, line productCheckLine) (string, string) {
	name := verifymodels.ProofProductName(framework)
	if line.FrameworkAvailable != nil && !*line.FrameworkAvailable {
		return ProductCheckNotChecked, ProductCheckNotCheckedAt + name + " is not installed"
	}
	switch framework {
	case intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph:
		return pinnedFrameworkAvailability(framework, name, line)
	case intakemodels.FrameworkPython:
		if line.FrameworkAvailable == nil || !*line.FrameworkAvailable {
			return ProductCheckNotChecked, ProductCheckNotCheckedAt + "Python is not available"
		}
	case intakemodels.FrameworkAgentSDK:
		pinned, err := shared.FrameworkVersionOf(intakemodels.FrameworkAgentSDK)
		if err != nil {
			return ProductCheckNotChecked, ProductCheckNotCheckedAt + err.Error()
		}
		if status, detail := agentSDKPackageStatus(request, pinned.Version); status != "" {
			return status, detail
		}
	}
	return "", ""
}

// pinnedFrameworkAvailability checks a pinned framework package is installed at the pinned version.
func pinnedFrameworkAvailability(framework string, name string, line productCheckLine) (string, string) {
	if line.FrameworkAvailable == nil || !*line.FrameworkAvailable {
		return ProductCheckNotChecked, ProductCheckNotCheckedAt + name + " is not installed"
	}
	pinned, err := shared.FrameworkVersionOf(framework)
	if err != nil {
		return ProductCheckNotChecked, ProductCheckNotCheckedAt + err.Error()
	}
	if line.FrameworkVersion != pinned.Version {
		return ProductCheckNotChecked, fmt.Sprintf("%s%s is %q, not the pinned version %s", ProductCheckNotCheckedAt, name, line.FrameworkVersion, pinned.Version)
	}
	return "", ""
}

// agentSDKPackageStatus checks the product's own node_modules holds the pinned Agent SDK package.
func agentSDKPackageStatus(request ProductCheckRequest, pinnedVersion string) (string, string) {
	if request.Store == nil {
		return ProductCheckNotChecked, ProductCheckNotCheckedAt + "Agent SDK is not installed"
	}
	manifestPath := path.Join(productCheckFolder(request, "agent-sdk"), "node_modules", "@anthropic-ai", "claude-agent-sdk", "package.json")
	content, err := request.Store.ReadFile(manifestPath)
	if err != nil {
		return ProductCheckNotChecked, ProductCheckNotCheckedAt + "Agent SDK is not installed at the pinned version " + pinnedVersion
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(content, &manifest); err != nil {
		return ProductCheckNotChecked, ProductCheckNotCheckedAt + "the Agent SDK package manifest cannot be read"
	}
	if manifest.Version != pinnedVersion {
		return ProductCheckNotChecked, fmt.Sprintf("%sAgent SDK is version %s, not the pinned version %s", ProductCheckNotCheckedAt, manifest.Version, pinnedVersion)
	}
	return "", ""
}

// checkProductRunsLevel runs level 3: the shared proof scenarios with sample data against the real product.
func checkProductRunsLevel(ctx context.Context, request ProductCheckRequest, framework string) (ProductCheckLevelResult, *verifymodels.ProofSheet, error) {
	if request.ProofRunner != nil {
		return runProductProofLevel(ctx, request.Spec, request.Intent, framework, request.ProofRunner)
	}
	runner, notChecked, ok := resolveProductProofRunner(request, framework)
	if !ok {
		return notChecked, nil, nil
	}
	return runProductProofLevel(ctx, request.Spec, request.Intent, framework, runner)
}

// runProductProofLevel runs the shared proof scenarios and turns the sheet into level 3.
func runProductProofLevel(ctx context.Context, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract,
	framework string, runner ProductRunner) (ProductCheckLevelResult, *verifymodels.ProofSheet, error) {
	level := ProductCheckLevelResult{Level: 3, Name: ProductCheckLevel3Name}
	sheet, err := RunProofScenariosWithSpec(ctx, spec, intent, framework, runner)
	if err != nil {
		return level, nil, err
	}
	return productCheckProofLevel(sheet), sheet, nil
}

// productProofRunner builds the real product proof runner, or a not-checked level when inputs are missing.
func resolveProductProofRunner(request ProductCheckRequest, framework string) (ProductRunner, ProductCheckLevelResult, bool) {
	level := ProductCheckLevelResult{Level: 3, Name: ProductCheckLevel3Name}
	if request.Store == nil || request.NodeRunner == nil || request.Spec == nil || request.Intent == nil {
		level.Status = ProductCheckNotChecked
		level.Detail = ProductCheckNotCheckedAt + "no proof runner or complete product inputs are available"
		return nil, level, false
	}
	projectDirectory := strings.TrimSpace(request.ProjectDirectory)
	if projectDirectory == "" {
		projectDirectory = request.Store.RootDirectory()
	}
	if projectDirectory == "" || strings.HasPrefix(projectDirectory, "memory://") {
		level.Status = ProductCheckNotChecked
		level.Detail = ProductCheckNotCheckedAt + "the product folder is not on disk, so --proof cannot run"
		return nil, level, false
	}
	runner, problem := newProductProofRunner(request, framework, projectDirectory)
	if problem != "" {
		level.Status = ProductCheckNotChecked
		level.Detail = ProductCheckNotCheckedAt + problem
		return nil, level, false
	}
	return runner, level, true
}

// newProductProofRunner chooses the proof runner by the framework's runtime, or returns a problem detail.
func newProductProofRunner(request ProductCheckRequest, framework string, projectDirectory string) (ProductRunner, string) {
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err != nil {
		return nil, err.Error()
	}
	switch program.Runtime {
	case shared.RuntimeNode:
		return &productProofRunner{nodeRunner: request.NodeRunner, program: program, projectDirectory: projectDirectory, timeout: request.Timeout}, ""
	case shared.RuntimePython:
		pythonProgram := strings.TrimSpace(request.PythonProgram)
		if pythonProgram == "" {
			pythonProgram = pythonProgramName
		}
		return &productProofRunner{nodeRunner: request.NodeRunner, program: program, projectDirectory: projectDirectory, pythonProgram: pythonProgram, timeout: request.Timeout}, ""
	}
	return unavailableProofRunner{framework: framework}, ""
}

// productCheckProofLevel turns a proof sheet into level 3: a failed row fails, an unrun row is not checked.
func productCheckProofLevel(sheet *verifymodels.ProofSheet) ProductCheckLevelResult {
	level := ProductCheckLevelResult{Level: 3, Name: ProductCheckLevel3Name}
	if sheet == nil {
		level.Status = ProductCheckNotChecked
		level.Detail = ProductCheckNotCheckedAt + "the proof did not produce a sheet"
		return level
	}
	if sheet.Failed() {
		level.Status = ProductCheckFailed
		level.Detail = sheet.FirstFailure()
		return level
	}
	if sheet.HasUnrun() {
		level.Status = ProductCheckNotChecked
		level.Detail = productCheckNotCheckedDetail(firstNotDoneProofDetail(sheet))
		return level
	}
	level.Status = ProductCheckPassed
	level.Detail = "the proof sheet passed every scenario except the one real email"
	return level
}

// firstNotDoneProofDetail returns the detail or label of the first not-done row besides the real-email row.
func firstNotDoneProofDetail(sheet *verifymodels.ProofSheet) string {
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail || row.Status != verifymodels.ProofStatusNotDone {
			continue
		}
		if row.Detail != "" {
			return row.Detail
		}
		return row.Label
	}
	return ""
}

// productCheckNotCheckedDetail normalises a proof not-done text into the fixed "not checked: <reason>" shape.
func productCheckNotCheckedDetail(detail string) string {
	trimmed := strings.TrimSpace(detail)
	lowered := strings.ToLower(trimmed)
	for _, prefix := range []string{"not done: not checked:", "not checked:", "not done:"} {
		if strings.HasPrefix(lowered, prefix) {
			trimmed = strings.TrimSpace(trimmed[len(prefix):])
			lowered = strings.ToLower(trimmed)
		}
	}
	if trimmed == "" {
		trimmed = "the proof did not run"
	}
	return ProductCheckNotCheckedAt + trimmed
}
