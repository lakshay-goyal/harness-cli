//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/app"
	"harness_cli/internal/config"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// waveFiveGoal is the goal text of the x-posting project the wave 5 rows seed.
const waveFiveGoal = "Post my content calendar to X three times a weekday"

// waveFiveGapsAdoptAnswers adopts the must gap and defers the should gap (S45 section 4.3).
const waveFiveGapsAdoptAnswers = `{"schema_version":1,"answers":{"adopt_all":"no","G1":"adopt","G2":"defer"}}`

// waveFiveGapsRejectAnswers rejects the must gap without an override.
const waveFiveGapsRejectAnswers = `{"schema_version":1,"answers":{"adopt_all":"no","G1":"reject","G1_reason":"Not needed for this test","G1_override":"no","G2":"adopt"}}`

// waveFiveGapsOverrideAnswers rejects the must gap with an override.
const waveFiveGapsOverrideAnswers = `{"schema_version":1,"answers":{"adopt_all":"no","G1":"reject","G1_reason":"Not needed for this test","G1_override":"yes","G2":"adopt"}}`

// waveFiveDesignPickBAnswers answers the design gate with variant b.
const waveFiveDesignPickBAnswers = `{"schema_version":1,"answers":{"design.pick_variant":"b","design.single_variant":"accept"}}`

// waveFiveUsage is the usage block of every scripted core result.
var waveFiveUsage = map[string]any{
	"model": "", "input_tokens": 100, "output_tokens": 20, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0002,
}

// waveFiveWriteScript writes scriptJSON to <dir>/core_script.json and returns the scripted environment.
func waveFiveWriteScript(t *testing.T, workingDirectory string, scriptJSON string) []string {
	t.Helper()

	scriptPath := filepath.Join(workingDirectory, "core_script.json")
	if err := os.WriteFile(scriptPath, []byte(scriptJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=scripted",
		"FORGE_CORE_SCRIPT="+scriptPath, "FORGE_JUDGE=scripted")
}

// waveFiveSeedSignedXPostingProject runs forge init, then saves the x-posting intent with a valid signature, the
// claims with today's UTC source dates, and passes the intake phase (S45 D09, D10).
func waveFiveSeedSignedXPostingProject(t *testing.T, workingDirectory string) {
	t.Helper()

	initEnvironment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, initEnvironment, "init", "demo", "--goal", waveFiveGoal)
	if exitCode != 0 {
		t.Fatalf("forge init exited %d: %s", exitCode, errorOutput)
	}
	saveE2EOpenRouterKey(t, workingDirectory)
	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	waveFiveSaveSignedIntent(t, forgeFileStore)
	waveFiveSaveTodayClaims(t, forgeFileStore)
	waveFivePassIntake(t, forgeFileStore)
}

// waveFiveSaveSignedIntent saves the x-posting intent signed with its own content hash.
func waveFiveSaveSignedIntent(t *testing.T, forgeFileStore types.FileStore) {
	t.Helper()

	intentRepository := intakerepositories.NewIntentRepository(forgeFileStore)
	intentService := intake.NewIntentService(intentRepository, testutil.DiscardLogger())
	intent := testutil.NewXPostingIntent()
	contentHash, err := intentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
}

// waveFiveSaveTodayClaims saves the verified claims with every source date set to today (UTC).
func waveFiveSaveTodayClaims(t *testing.T, forgeFileStore types.FileStore) {
	t.Helper()

	today := time.Now().UTC().Format("2006-01-02")
	claims := testutil.NewXPostingClaims()
	for claimIndex := range claims {
		for sourceIndex := range claims[claimIndex].Sources {
			claims[claimIndex].Sources[sourceIndex].Retrieved = today
			claims[claimIndex].Sources[sourceIndex].Published = today
		}
	}
	if err := researchrepositories.NewResearchRepository(forgeFileStore).AppendClaims(claims); err != nil {
		t.Fatalf("could not append the claims: %v", err)
	}
}

// waveFivePassIntake starts intake, records the signed gate as the user and completes the phase.
func waveFivePassIntake(t *testing.T, forgeFileStore types.FileStore) {
	t.Helper()

	phaseService := shared.NewPhaseService(sharedrepositories.NewProjectRepository(forgeFileStore),
		sharedrepositories.NewAuditRepository(forgeFileStore), testutil.DiscardLogger(), time.Now)
	if err := phaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("could not start intake: %v", err)
	}
	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateIntentSigned, Decision: "approved", DecidedBy: "user", DecidedAt: time.Now().UTC()}
	if err := phaseService.RecordGate(gate); err != nil {
		t.Fatalf("could not record the intent gate: %v", err)
	}
	if err := phaseService.CompletePhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("could not complete intake: %v", err)
	}
}

// waveFiveBuildDesignScript returns the core script of the design rows (S45 section 4.3).
func waveFiveBuildDesignScript(t *testing.T, variantCBreaksLint bool) string {
	t.Helper()

	coreEntries := []any{
		waveFiveCoreEntry("researcher", "Task: draft_reference_and_gaps.", "research drafted", "sess-research-1", map[string]any{
			"steps": []any{map[string]any{"text": "Post at most 3 times per day", "claim_ids": []string{"C7"}}},
			"gaps": []any{
				map[string]any{"severity": "must", "request_says": "post whenever content is ready",
					"practice_says": "stay inside the platform rate limit", "claim_ids": []string{"C7"}},
				map[string]any{"severity": "should", "request_says": "no retry rule",
					"practice_says": "retry rate-limited posts later", "claim_ids": []string{"C7"}},
			},
		}),
		waveFiveCoreEntry("architect", "design context · run", "context read", "sess-design-base", map[string]any{
			"blocks": []any{map[string]any{"id": "read_news", "block": "feed.read"}, map[string]any{"id": "log_news", "block": "log.write"}},
			"plan": []any{
				map[string]any{"step": "schedule", "serves": []string{"R1"}, "because": "posts the content calendar"},
				map[string]any{"step": "draft", "serves": []string{"R1", "R3"}, "because": "drafts match the brand voice"},
				map[string]any{"step": "dedupe", "serves": []string{"R2"}, "because": "no row is posted twice"},
				map[string]any{"step": "approve", "serves": []string{"R1"}, "because": "a person approves before each write"},
				map[string]any{"step": "failure_log", "serves": []string{"R2"}, "because": "logs a failed send"},
			},
			"conflicts": []any{}, "missing": []any{},
		}),
		waveFiveVariantEntry(t, "a", "simplest", "Approve every post", false),
		waveFiveVariantEntry(t, "b", "cheapest", "Approve every post", false),
		waveFiveVariantEntry(t, "c", "careful", "Approve every post", variantCBreaksLint),
		waveFiveLintRepairEntry(t, "c", "careful", "Approve every post", variantCBreaksLint),
	}
	judgeEntries := []any{map[string]any{
		"rubric_contains": "", "materials_contains": "", "max_uses": 0,
		"result": map[string]any{
			"verdict": map[string]any{"findings": []any{map[string]any{
				"severity": "minor", "category": "clarity", "node": "", "problem": "the summary does not mention the retry rule",
				"fix": "name the retry rule in the summary", "evidence": "id: x-scheduled-posts"}}},
			"model_family": "gpt", "fell_back": false, "usage": waveFiveUsage,
		},
	}}
	scriptBytes, err := json.Marshal(map[string]any{"schema_version": 1, "core": coreEntries, "judge": judgeEntries})
	if err != nil {
		t.Fatalf("could not build the script: %v", err)
	}
	return string(scriptBytes)
}

// waveFiveCoreEntry returns one scripted core entry; structuredOutput may be nil.
func waveFiveCoreEntry(profile string, promptContains string, finalText string, sessionID string, structuredOutput any) map[string]any {
	result := map[string]any{
		"session_id": sessionID, "final_text": finalText, "stop_reason": "completed", "num_turns": 1, "usage": waveFiveUsage,
	}
	if structuredOutput != nil {
		result["structured_output"] = structuredOutput
	}
	return map[string]any{"profile": profile, "prompt_contains": promptContains, "max_uses": 0, "result": result}
}

// waveFiveVariantEntry returns the architect entry of one variant; the spec is the x-posting fixture.
func waveFiveVariantEntry(t *testing.T, letter string, style string, title string, dropIdempotencyKey bool) map[string]any {
	t.Helper()

	proposal := map[string]any{
		"schema_version": 1, "variant": letter, "style": style, "title": title,
		"summary": "A human approves each post.", "tradeoffs": []string{"slower"},
		"spec": waveFiveFixtureSpec(t, dropIdempotencyKey),
	}
	return waveFiveCoreEntry("architect", "variant: "+letter+" · style: "+style, "variant "+letter, "sess-design-"+letter, proposal)
}

// waveFiveLintRepairEntry answers the lint repair of a variant with the same proposal: a repair that fixes nothing,
// so a variant that broke lint still cannot be picked.
func waveFiveLintRepairEntry(t *testing.T, letter string, style string, title string, dropIdempotencyKey bool) map[string]any {
	t.Helper()

	entry := waveFiveVariantEntry(t, letter, style, title, dropIdempotencyKey)
	entry["prompt_contains"] = "variant: " + letter + " · repair lint"
	return entry
}

// waveFiveFixtureSpec loads x_posting_valid.yaml; with dropIdempotencyKey the external_write node loses its key (S45 D11).
func waveFiveFixtureSpec(t *testing.T, dropIdempotencyKey bool) *designmodels.WorkflowSpec {
	t.Helper()

	specDirectory := t.TempDir()
	if err := os.WriteFile(filepath.Join(specDirectory, "spec.yaml"), testutil.SpecTestdata(t, "x_posting_valid.yaml"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := designrepositories.NewSpecRepository(storage.NewLocalFileStore(specDirectory)).FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the fixture spec: %v", err)
	}
	applyE2ELintCleanFixtureRules(spec)
	if !dropIdempotencyKey {
		return spec
	}
	for nodeIndex := range spec.Nodes {
		if spec.Nodes[nodeIndex].Effects == designmodels.NodeEffectExternalWrite {
			spec.Nodes[nodeIndex].IdempotencyKey = ""
		}
	}
	return spec
}

// applyE2ELintCleanFixtureRules makes the old x-posting fixture satisfy the newer S05 lint rules (L0-10 concrete
// source, L0-13 failure route, L0-14 good example) when the design service attaches the signed target. The old
// spec file stays unchanged for the unit tests that compare it field by field.
func applyE2ELintCleanFixtureRules(spec *designmodels.WorkflowSpec) {
	for nodeIndex := range spec.Nodes {
		node := &spec.Nodes[nodeIndex]
		switch node.ID {
		case "next_post":
			// The old fixture predates blocks; keep its connector call but do not call it a block read step for
			// the newer L0-10 rule, which asks new block-based designs to name their source in settings.
			node.Effects = designmodels.NodeEffectNone
		case "guard":
			node.OnFail = "route(failure_log)"
			if len(node.Verify.Fixtures) == 0 {
				node.Verify.Fixtures = []string{"good_example"}
			}
		case "publish":
			if node.In != nil && node.In["link"] == "draft.out.link" {
				node.In["link"] = "draft.out.link?"
			}
		}
	}
	hasFailureLog := false
	for _, node := range spec.Nodes {
		if node.ID == "failure_log" {
			hasFailureLog = true
			break
		}
	}
	if !hasFailureLog {
		spec.Nodes = append(spec.Nodes, designmodels.SpecNode{
			ID: "failure_log", Kind: designmodels.NodeKindAction,
			Uses: "mcp:filesystem/write_log", Effects: designmodels.NodeEffectNone,
		})
		spec.Edges = append(spec.Edges, [2]string{"guard", "failure_log"})
	}
}

// waveFiveWriteAnswers writes an answer file next to the project and returns its path.
func waveFiveWriteAnswers(t *testing.T, workingDirectory string, fileName string, answersJSON string) string {
	t.Helper()

	answersPath := filepath.Join(workingDirectory, fileName)
	if err := os.WriteFile(answersPath, []byte(answersJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	return answersPath
}

// waveFiveRunExpecting runs forge and fails the test unless it exits with wantExit; it returns standard output.
func waveFiveRunExpecting(t *testing.T, workingDirectory string, environment []string, wantExit int, arguments ...string) string {
	t.Helper()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
	if exitCode != wantExit {
		t.Fatalf("forge %s: expected exit %d, got %d\nstdout: %s\nstderr: %s", strings.Join(arguments, " "), wantExit, exitCode, standardOutput, errorOutput)
	}
	return standardOutput
}

// waveFiveSeedGapsAndDecide seeds the project, runs gaps, and adopts the must gap so research has passed.
func waveFiveSeedGapsAndDecide(t *testing.T, workingDirectory string, variantCBreaksLint bool) []string {
	t.Helper()

	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveFiveBuildDesignScript(t, variantCBreaksLint))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", answersPath)
	return environment
}

// waveFiveAuditText returns the text of .forge/audit.jsonl.
func waveFiveAuditText(t *testing.T, workingDirectory string) string {
	t.Helper()

	return string(readForgeFile(t, workingDirectory, "audit.jsonl"))
}

// waveFiveRequireNoFile fails the test when the path exists.
func waveFiveRequireNoFile(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Stat(path); err == nil {
		t.Errorf("expected %s not to exist", path)
	}
}

// waveFiveStatus is the part of `forge status --json` that the wave 5 rows read.
type waveFiveStatus struct {
	Phases []struct {
		Phase  string `json:"phase"`
		Status string `json:"status"`
		Gate   string `json:"gate"`
	} `json:"phases"`
}

// waveFiveReadStatus runs forge status --json and returns the decoded phases together with the raw text.
func waveFiveReadStatus(t *testing.T, workingDirectory string, environment []string) (waveFiveStatus, string) {
	t.Helper()

	statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status", "--json")
	var status waveFiveStatus
	if err := json.Unmarshal([]byte(statusOutput), &status); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, statusOutput)
	}
	return status, statusOutput
}

// S37 T35, S45 T05 (R05): gaps writes three files, decide adopts, research passes.
func TestGapsWritesFilesAndDecideAdoptPassesResearch(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveFiveBuildDesignScript(t, false))

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")

	for _, fileName := range []string{"reference.json", "gaps.json", "brief.md"} {
		if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "research", fileName)); err != nil {
			t.Errorf("missing research/%s: %v", fileName, err)
		}
	}
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)
	decideOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", answersPath)
	wantLine := "Gaps decided: adopted 1 · rejected 0 (0 override) · deferred 1. Research passed (gate gaps_acknowledged approved)."
	if !strings.Contains(decideOutput, wantLine) {
		t.Errorf("expected line %q in:\n%s", wantLine, decideOutput)
	}
	status, statusOutput := waveFiveReadStatus(t, workingDirectory, environment)
	researchPassed := false
	for _, phase := range status.Phases {
		if phase.Phase == "research" && phase.Status == "passed" {
			researchPassed = true
		}
	}
	if !researchPassed {
		t.Errorf("expected research passed:\n%s", statusOutput)
	}
}

// S37 T36, S45 T06 (R06): rejecting the must gap exits 7 until it is overridden.
func TestGapsDecideRejectingAMustGapExitsSevenUntilOverridden(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveFiveBuildDesignScript(t, false))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")

	rejectPath := waveFiveWriteAnswers(t, workingDirectory, "reject.json", waveFiveGapsRejectAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 7, "gaps", "decide", "--answers", rejectPath)

	auditAfterReject := waveFiveAuditText(t, workingDirectory)
	if !strings.Contains(auditAfterReject, "gaps_acknowledged") || !strings.Contains(auditAfterReject, "rejected") {
		t.Errorf("expected a rejected gaps_acknowledged audit line:\n%s", auditAfterReject)
	}
	overridePath := waveFiveWriteAnswers(t, workingDirectory, "override.json", waveFiveGapsOverrideAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", overridePath)
	if !strings.Contains(waveFiveAuditText(t, workingDirectory), "gap_override") {
		t.Error("expected a gap_override audit line after the override")
	}
}

// S38 T47, S45 T07 (R07): design proposes three variants and picks b.
func TestDesignProposesThreeVariantsAndPicksB(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", answersPath)

	for _, letter := range []string{"a", "b", "c"} {
		for _, fileName := range []string{"spec.yaml", "score.json", "review.json", "lint.json", "variant.json"} {
			if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "variants", letter, fileName)); err != nil {
				t.Errorf("missing variants/%s/%s: %v", letter, fileName, err)
			}
		}
		reviewText := string(readForgeFile(t, workingDirectory, filepath.Join("variants", letter, "review.json")))
		if !strings.Contains(reviewText, `"tag": "spec_review"`) && !strings.Contains(reviewText, `"tag":"spec_review"`) {
			t.Errorf("variants/%s/review.json has no spec_review tag:\n%s", letter, reviewText)
		}
	}
	if !bytes.Equal(readForgeFile(t, workingDirectory, "spec.yaml"), readForgeFile(t, workingDirectory, filepath.Join("variants", "b", "spec.yaml"))) {
		t.Error("expected spec.yaml to equal variants/b/spec.yaml")
	}
	_, statusOutput := waveFiveReadStatus(t, workingDirectory, environment)
	if !strings.Contains(statusOutput, "variant_picked") || !strings.Contains(statusOutput, "approved") {
		t.Errorf("expected gate variant_picked approved:\n%s", statusOutput)
	}
}

// S44 T34, S45 T08 (R10): simulate before build exits 5 and creates no .forge/sim.
func TestSimulateBeforeBuildExitsWithGateNotPassed(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", waveFiveGoal)
	writeForgeFile(t, workingDirectory, "spec.yaml", testutil.SpecTestdata(t, "x_posting_valid.yaml"))
	writeForgeFile(t, workingDirectory, "intent.yaml", []byte(testutil.JobSearchIntentYAML))

	waveFiveRunExpecting(t, workingDirectory, environment, 5, "simulate")

	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "sim"))
}

// S38 T48, S45 T09 (R08): diff compares two saved variants and prints a score row.
func TestDiffComparesTwoSavedVariants(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", answersPath)

	diffOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "diff", "a", "b")

	if !strings.Contains(diffOutput, "score") {
		t.Errorf("expected a score row in:\n%s", diffOutput)
	}
}

// waveFiveNodeIsReady skips the test unless Node 22.18 or newer is on PATH (S45 E01).
func waveFiveNodeIsReady(t *testing.T) {
	t.Helper()

	output, nodeError := exec.CommandContext(t.Context(), "node", "--version").Output()
	if nodeError != nil || !waveTwoVersionIsAtLeast(string(output), 22, 18) {
		t.Skip("node >= 22.18 not available")
	}
}

// S42 T26, S43 T23, S45 T11 (R11): the wired L1 and L2 services run on a compiled x-posting project.
func TestWiredLayerServicesRunOnACompiledProject(t *testing.T) {
	waveFiveNodeIsReady(t)
	workingDirectory := t.TempDir()
	waveFourCompileSetup(t, workingDirectory)
	t.Setenv("FORGE_DIR", filepath.Join(workingDirectory, ".forge"))
	t.Setenv("FORGE_PROJECT_DIR", workingDirectory)
	appConfig, err := config.Load()
	if err != nil {
		t.Fatalf("could not load the config: %v", err)
	}
	application, err := app.NewApp(appConfig)
	if err != nil {
		t.Fatalf("could not build the app: %v", err)
	}
	if _, err := application.CompileService.Compile(context.Background(), "", ""); err != nil {
		t.Fatalf("could not compile the project: %v", err)
	}
	spec, err := application.SpecService.GetSpec("")
	if err != nil {
		t.Fatal(err)
	}

	l1Layer, err := application.L1RunnerService.RunNodeTests(context.Background(), nil)
	if err != nil {
		t.Fatalf("RunNodeTests failed: %v", err)
	}
	if len(l1Layer.Nodes) != len(spec.Nodes) {
		t.Errorf("expected %d node results, got %d", len(spec.Nodes), len(l1Layer.Nodes))
	}
	for _, nodeResult := range l1Layer.Nodes {
		if nodeResult.Status == sharedmodels.CheckStatusPass {
			t.Errorf("node %s must not pass without test files", nodeResult.ID)
		}
	}
	edgeLayer, err := application.EdgeTestService.RunEdgeTests(context.Background())
	if err != nil {
		t.Fatalf("RunEdgeTests failed: %v", err)
	}
	if len(edgeLayer.Edges) == 0 || len(edgeLayer.Edges) > len(spec.Edges) {
		t.Errorf("expected between 1 and %d edge results, got %d", len(spec.Edges), len(edgeLayer.Edges))
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, "tests", "edges", "edge_harness.ts")); err != nil {
		t.Errorf("missing tests/edges/edge_harness.ts: %v", err)
	}
}

// S38 T49, S45 T12 (R09): pick refuses a variant that failed lint and writes no spec.yaml.
func TestDesignPickRefusesAVariantThatFailedLint(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, true)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--no-pick")

	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "variants", "c", "lint.json")); err != nil {
		t.Errorf("missing variants/c/lint.json: %v", err)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 6, "design", "pick", "c")
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "spec.yaml"))
}

// S32 T12, S45 T14 (R07): each variant is reviewed by the scripted judge and the review is saved.
func TestDesignReviewsEachVariantWithTheScriptedJudge(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--no-pick")

	for _, letter := range []string{"a", "b", "c"} {
		var review designmodels.SpecReview
		reviewBytes := readForgeFile(t, workingDirectory, filepath.Join("variants", letter, "review.json"))
		if err := json.Unmarshal(reviewBytes, &review); err != nil {
			t.Fatalf("variants/%s/review.json does not decode: %v", letter, err)
		}
		if review.Tag != "spec_review" || review.Reviewer != "spec_reviewer" || review.SpecPath != "variants/"+letter+"/spec.yaml" {
			t.Errorf("unexpected review header for %s: %+v", letter, review)
		}
		if len(review.Findings) != 1 || review.Findings[0].ID != "F1" || review.Findings[0].Severity != "minor" ||
			review.Findings[0].Problem != "the summary does not mention the retry rule" {
			t.Errorf("unexpected findings for %s: %+v", letter, review.Findings)
		}
	}
}

// S45 T16 (E03, E14, E15): a project folder with spaces and a relative FORGE_DIR still start forge.
func TestForgeStartsWithASpacedProjectFolderAndARelativeForgeDirectory(t *testing.T) {
	workingDirectory := filepath.Join(t.TempDir(), "my project")
	if err := os.MkdirAll(workingDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_DIR=.forge")

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "version")
}

// S45 T17 (E17): forge gaps run twice and with --refresh overwrites the research files and keeps one valid gaps.json.
func TestGapsRunTwiceKeepsOneValidGapsFile(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveFiveBuildDesignScript(t, false))

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "--refresh")

	var gapList researchmodels.GapList
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("research", "gaps.json")), &gapList); err != nil {
		t.Fatalf("gaps.json does not decode: %v", err)
	}
	if len(gapList.Gaps) != 2 {
		t.Errorf("expected 2 gaps after two runs, got %d", len(gapList.Gaps))
	}
}

// S45 T18 (E18): a second decide after research passed exits 4 and adds no second gate line.
func TestGapsDecideTwiceExitsFourAndWritesNoSecondGate(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)
	auditBefore := strings.Count(waveFiveAuditText(t, workingDirectory), "gaps_acknowledged")
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "gaps_answers.json", waveFiveGapsAdoptAnswers)

	waveFiveRunExpecting(t, workingDirectory, environment, 4, "gaps", "decide", "--answers", answersPath)

	if auditAfter := strings.Count(waveFiveAuditText(t, workingDirectory), "gaps_acknowledged"); auditAfter != auditBefore {
		t.Errorf("expected %d gaps_acknowledged lines, got %d", auditBefore, auditAfter)
	}
}

// S45 T19 (E19): decide with a missing answers file exits 3 (S19 R17 ErrAnswerFileNotFound).
func TestGapsDecideWithAMissingAnswersFileExitsThree(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveFiveBuildDesignScript(t, false))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps")

	waveFiveRunExpecting(t, workingDirectory, environment, 3, "gaps", "decide", "--answers", filepath.Join(workingDirectory, "nope.json"))
}

// S45 T20 (E23): design before research has passed exits 5 and writes no variants.
func TestDesignBeforeResearchPassedExitsFive(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveFiveBuildDesignScript(t, false))
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)

	waveFiveRunExpecting(t, workingDirectory, environment, 5, "design", "--answers", answersPath)

	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "variants"))
}

// S45 T21 (E24): design with an unsupported variant count exits 2.
func TestDesignWithAnUnsupportedVariantCountExitsTwo(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)

	for _, count := range []string{"0", "4"} {
		waveFiveRunExpecting(t, workingDirectory, environment, 2, "design", "--variants", count)
	}
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "variants"))
}

// S45 T22 (E25, E26): pick with a bad letter exits 2, and pick before any design exits 3.
func TestDesignPickWithABadLetterExitsTwoAndWithoutVariantsExitsThree(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)

	for _, letter := range []string{"d", "A", ""} {
		waveFiveRunExpecting(t, workingDirectory, environment, 2, "design", "pick", letter)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 3, "design", "pick", "b")
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "spec.yaml"))
}

// S45 T23 (E30, E31): diff with bad arguments exits 2, and diff before any design exits 3.
func TestDiffWithBadArgumentsExitsTwoAndWithoutVariantsExitsThree(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)

	waveFiveRunExpecting(t, workingDirectory, environment, 2, "diff", "a")
	waveFiveRunExpecting(t, workingDirectory, environment, 2, "diff", "a", "a")
	waveFiveRunExpecting(t, workingDirectory, environment, 3, "diff", "a", "b")
}

// S45 T24 (E32): simulate with a bad window or seed exits 2 and creates no .forge/sim.
func TestSimulateWithABadWindowOrSeedExitsTwo(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", waveFiveGoal)

	waveFiveRunExpecting(t, workingDirectory, environment, 2, "simulate", "--window", "0d")
	waveFiveRunExpecting(t, workingDirectory, environment, 2, "simulate", "--window", "abc")
	waveFiveRunExpecting(t, workingDirectory, environment, 2, "simulate", "--seed", "-1")
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "sim"))
}

// S45 T26 (E28, E07): running design twice overwrites the variants and spec.yaml stays equal to variants/b.
func TestDesignRunTwiceKeepsSpecEqualToThePickedVariant(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "design_answers.json", waveFiveDesignPickBAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", answersPath)
	firstSpec := readForgeFile(t, workingDirectory, "spec.yaml")

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--answers", answersPath)

	if !bytes.Equal(firstSpec, readForgeFile(t, workingDirectory, "spec.yaml")) {
		t.Error("expected spec.yaml to be byte-equal after the second design run")
	}
	if !bytes.Equal(readForgeFile(t, workingDirectory, "spec.yaml"), readForgeFile(t, workingDirectory, filepath.Join("variants", "b", "spec.yaml"))) {
		t.Error("expected spec.yaml to equal variants/b/spec.yaml")
	}
}
