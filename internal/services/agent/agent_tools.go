package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/verifydtos"
	"harness_cli/internal/mappers/buildmappers"
	"harness_cli/internal/mappers/designmappers"
	"harness_cli/internal/mappers/simulatemappers"
	"harness_cli/internal/mappers/verifymappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/types"
)

// Tool settings and limits.
const (
	defaultDesignVariantCount = 1
	minDesignVariantCount     = 1
	maxDesignVariantCount     = 3
	maxDesignGuidanceLength   = 1000 // runes of run_design guidance
	defaultSimulationWindow   = "7d"
	MaxProjectFileBytes       = 64 << 10
	defaultProjectName        = "workflow"
	askUserQuestionID         = "agent.ask_user"
	savedAnswerNotice         = " (the user gave this answer earlier; it is saved in .forge/config.json, so they were not asked again)"
	signIntentQuestionID      = "agent.sign_intent"
	forgeFolderPrefix         = ".forge/" // where the stages save their files, as seen from the project folder
	maxNamedFailedChecks      = 5         // failed simulation checks an error names
	maxFailedCheckTextLength  = 300       // characters of each text of a named check
)

// run_research: the names of its steps, the from_scratch question, and the advice its failures give the agent.
// No advice ever tells the agent to use from_scratch: only the person may start research over (D1713, D1732).
const (
	researchStepFacets      = "research facets"
	researchStepQuoteCheck  = "quote check"
	researchStepGapAnalysis = "gap analysis"

	researchFromScratchQuestionID = "agent.research_from_scratch"
	researchFromScratchQuestion   = "Forget all research (%d claims) and start again? This runs every researcher again and costs money."
	researchFromScratchWhy        = "Without starting over, finished facets and checked claims are kept and only the missing steps run."
	ResearchKeptResult            = "the person chose to keep the research; nothing was wiped. Call run_research without from_scratch."

	RetryWithoutFromScratchAdvice = "Call run_research again without from_scratch; finished steps are not run again."
	QuoteCheckStoppedAdvice       = "Retry run_research later without from_scratch; the claims checked so far are kept."
	JudgeFailedAdvice             = "The judge could not check the claims. Tell the person to fix the judge (codex, or FORGE_JUDGE) or retry run_research later without from_scratch. Never use from_scratch for this."
	NoVerifiedClaimsAdvice        = "No claim could be verified. Tell the person and ask what to do; only they may decide to start research over."
	RetryFacetsAdvice             = "Call run_research again without from_scratch to retry only the failed facets."
	ResearchDoneNext              = "Research is done up to the gap decisions. Call decide_gaps next."
)

// Tool descriptions: what the model reads to pick a tool.
const (
	projectStatusDescription     = "Show the project's phases (intake, research, design, build, verify, simulate) with their status (pending, running, passed, blocked, stale), the goal and the cost so far. Says when there is no project yet. stopped_run is there when Forge stopped the last run of the deployed workflow before it started; tell the user its reason."
	startProjectDescription      = "Create the project if there is none, then interview the user about the goal and write .forge/intent.yaml (phase 0, intake). The user answers the interview questions directly; you only pass the goal. Forge reads .forge/config.json (framework and choices from login, every answer and decision, with old answers.json still read), so only questions without a saved answer are asked; the framework picked at login is never asked again. The framework is fixed: naming another one in the goal changes nothing, and forgetting or changing the slot framework fails with framework_is_fixed. Only the user can change it, by editing \"framework\" in .forge/config.json. When the user changes a requirement (in an interview answer or in chat) and says the new value, pass it in change_answers: it replaces the saved answer and is not asked again; also pass the goal reworded with the change so goal and answers agree. Use forget_answers only when the user wants to be asked a question again without saying the new value. Slot ids: autonomy, irreversible_actions, accounts, schedule, outputs, inputs, budget, owner_timezone, failure_notify, constraints, canary_runs, plus the recipe's own slots. success_criteria is not a slot: when the only problem left is the success criteria, call start_project again with no change_answers and the intake asks the person. On a signed contract, change_answers or forget_answers reopen it: the signed version is kept in .forge/intent/previous/, the contract is no longer signed, research, design and build become stale and run again, and the contract must be signed again with sign_intent before anything goes on. A deployed workflow's contract cannot be reopened. Without a change a signed contract is left as it is and start_project only reports the status."
	showIntentDescription        = "Show the intent contract (.forge/intent.yaml): goal, trigger, success criteria, autonomy, data, framework, and whether it is signed."
	signIntentDescription        = "Ask the user to confirm the intent contract and sign it. Signing completes intake. The user is asked directly."
	runResearchDescription       = "Run the research phase: research facets (services, APIs, limits, risks), quote checks of every claim, and the gap analysis against a reference workflow. Afterwards call decide_gaps."
	decideGapsDescription        = "Let the user decide every gap the research found (accept, skip, …). The user is asked directly. Completes research."
	runDesignDescription         = "Run the design phase: propose 1 to 3 design variants (default 1), score them and let the user accept one, change something or show alternatives. The pick becomes .forge/spec.yaml. Returns picked and a short line per variant; show_spec shows the design itself. When a design failed, call it again with guidance that names what to do differently (the failed block or setting and what to use instead); never repeat the same failed call. For a small problem in a saved design later, use repair_spec instead of starting a new design."
	showSpecDescription          = "Show the whole picked workflow spec (.forge/spec.yaml): the trigger, every node with its block and settings, the connections and the hash. Call it before repair_spec to get the node ids and field names."
	lintSpecDescription          = "Run the L0 lint rules on the spec: secrets, autonomy gate, idempotency, data egress, rate limits, cost budget, DAG shape and traceability. Returns every finding. When a finding is a small design mistake, fix it with repair_spec, not a new design."
	showDiagramDescription       = "Draw the spec as a Mermaid flowchart and return the Mermaid text."
	runBuildDescription          = "Run the build phase: write every node and prompt in the framework picked in intake, generate L1 tests and run them. Also writes .env and .env.example with the secrets the workflow needs. For python, crewai and langgraph it first asks the user once whether the packages may be installed in the project folder. When export.built_not_run is true, the product was built but never ran and the build phase stays open: say \"built, not run\", never \"done\", tell the user what not_finished says, and do not go on to verify. If the build catches a small design problem, use repair_spec to change the design; do not start a new design."
	checkSecretsDescription      = "List the secrets (API keys, tokens) the workflow needs, which are still empty, and the .env file to fill. Call before run_verify and run_simulation. If anything is missing, stop and ask the user to fill the file."
	runVerifyDescription         = "Run the verification ladder L0–L4 on the build and repair failures within the fix-loop budget. Returns the verdict, the status of every layer and the problems; blocked says why the repairs stopped; report_path is the file with everything."
	runSimulationDescription     = "Simulate the workflow on a virtual clock with fault injection. Sends that go through Forge's connectors and blocks are stubbed; a step whose code opens its own connection is refused and fails. Returns the status, the test status, every assertion, the proof sheet and the first lines of the timeline; result_path is the file with everything. A failed simulation names its failed checks."
	collectAcceptanceDescription = "Show the user sample outputs of a simulation, let them rate each one and accept or reject. The user is asked directly."
	renderReportDescription      = "Write the HTML verification report of the latest verify run and return its path and verdict."
	readProjectFileDescription   = "Read a text file inside the project (for example .forge/spec.yaml, .forge/intent.yaml, a generated node). Find what you need with grep_project or list_project_files first, then read only the lines you need: offset is the first line (counting from 1), limit the number of lines (default 400, at most 2000). A small file comes back whole; a long file, or any read with offset or limit, comes back as a window under a header such as \"lines 120-180 of 950\". A line that is too long is cut, with its full length named: search it with grep_project. Of a very large file the first 32 MiB can be read. Binary files are refused. Secret files (.env, credentials) are never readable."
	askUserDescription           = "Ask the user one question and wait for the answer. Use only for decisions no other tool asks. Never ask for a secret. Read .forge/config.json first and do not ask what is already answered there. Write the question in short, plain words a non-technical person understands, and give 2 to 4 short options (the answers the person most likely means, most likely first, never \"other\"): the person picks one with a key press or types their own answer. Ask one thing per question. The answer is saved in .forge/config.json, and the same question is answered from it without asking again; set ask_again only when the user wants to change that answer."
)

// The description of repair_spec shows how to write a change: one line per op and a whole example, so the model does not
// learn the form by failing.
const (
	repairSpecExample     = `{"reason":"write the report to the folder the person named","changes":[{"op":"set","node":"save","field":"settings.path","value":"/data/report.md"}]}`
	repairSpecDescription = "Suggest a small change to the saved design .forge/spec.yaml: a reason plus a list of changes. It never edits any other file. Call show_spec first for the node ids and field names. Each change has an op and the fields that op needs:" +
		"\n- set: node, field, value. Writes one field inside a node. field uses dots to go deeper, for example prompt or settings.url." +
		"\n- remove: node, field. Deletes one field inside a node." +
		"\n- add_node: node, as the whole node object with its id and kind." +
		"\n- remove_node: node. Its connections are removed too." +
		"\n- add_edge: from, to. Connects two nodes by their ids." +
		"\n- remove_edge: from, to." +
		"\nOnly nodes and their connections can be changed, not the trigger or the schemas. Forge applies all changes or none to a copy, runs all checks, shows the difference and asks the person yes or no; without a person it shows the suggestion and saves nothing. Refuses a change of framework, recipient, schedule, approval or spending limit, and refuses while a live deployment uses the design." +
		"\nExample: " + repairSpecExample
)

// Tool argument schemas (JSON Schema).
const (
	noArgumentsSchema       = `{"type":"object","properties":{},"additionalProperties":false}`
	startProjectSchema      = `{"type":"object","properties":{"goal":{"type":"string","description":"the automation the user wants, in their words (at most 500 characters)"},"forget_answers":{"type":"array","items":{"type":"string"},"description":"slot ids whose saved answers the user wants to change, so the interview asks them again; leave empty to reuse every saved answer"},"change_answers":{"type":"array","items":{"type":"object","properties":{"slot":{"type":"string","description":"slot id, for example schedule"},"answer":{"type":"string","description":"the new answer in the user's own words, for example every hour; never a value the user did not say"}},"required":["slot","answer"],"additionalProperties":false},"description":"requirements the user changed, with the new answer; each replaces the saved answer without asking again"}},"required":["goal"],"additionalProperties":false}`
	runResearchSchema       = `{"type":"object","properties":{"from_scratch":{"type":"boolean","description":"only when the person asked to start research over: forget every finished facet and claim and pay for all research again. Forge asks the person first. Never use it to recover from a failure."}},"additionalProperties":false}`
	runDesignSchema         = `{"type":"object","properties":{"variants":{"type":"integer","minimum":1,"maximum":3,"description":"how many variants to propose (default 1)"},"guidance":{"type":"string","maxLength":1000,"description":"optional: what the design must do differently, in plain words, from the person's words or from a failed design (for example: no AI step; build the markdown with text.format; write the file with file.write)"}},"additionalProperties":false}`
	runSimulationSchema     = `{"type":"object","properties":{"window":{"type":"string","description":"virtual time to simulate, <n>h or <n>d, between 1h and 90d (default 7d)"},"faults":{"type":"boolean","description":"inject faults: timeouts, rate limits, bad data (default true)"}},"additionalProperties":false}`
	collectAcceptanceSchema = `{"type":"object","properties":{"simulation_run_id":{"type":"string","description":"the run_id from run_simulation; blank takes the latest"}},"additionalProperties":false}`
	readProjectFileSchema   = `{"type":"object","properties":{"path":{"type":"string","description":"path relative to the project folder"},"offset":{"type":"integer","minimum":1,"description":"first line to read, counting from 1"},"limit":{"type":"integer","minimum":1,"maximum":2000,"description":"number of lines to read; default 400"}},"required":["path"],"additionalProperties":false}`
	repairSpecSchema        = `{"type":"object","properties":{"reason":{"type":"string","description":"why the design needs this small change"},"changes":{"type":"array","minItems":1,"description":"the changes, applied in order, all or none","items":{"type":"object","properties":{"op":{"enum":["set","remove","add_node","remove_node","add_edge","remove_edge"],"description":"what this change does; the tool description says which fields each op needs"},"node":{"description":"the id of the node; for add_node the whole node as an object"},"field":{"type":"string","description":"set and remove: the field inside the node, with dots to go deeper, for example settings.url"},"value":{"description":"set: the new value, as text, number, true or false, list or object"},"from":{"type":"string","description":"add_edge and remove_edge: the id of the node the connection starts at"},"to":{"type":"string","description":"add_edge and remove_edge: the id of the node the connection ends at"}},"required":["op"],"additionalProperties":false}}},"required":["reason","changes"],"additionalProperties":false}`
	askUserSchema           = `{"type":"object","properties":{"question":{"type":"string"},"options":{"type":"array","items":{"type":"string"},"description":"2 to 4 likely answers to pick from; the person can still type their own. Leave empty only when no likely answers exist"},"ask_again":{"type":"boolean","description":"true only when the user wants to change an earlier answer to this same question"}},"required":["question"],"additionalProperties":false}`
)

// secretFileNames are files read_project_file, grep_project and list_project_files never open or show, whatever
// folder they are in: env files, credential stores of common tools, and private keys.
var secretFileNames = []string{
	".env", ".envrc", "credentials.json", "credentials", "secrets.json", "secrets.yaml", "secrets.yml",
	".netrc", ".npmrc", ".pypirc", ".git-credentials", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519",
	"terraform.tfvars", "terraform.tfstate",
}

// secretFileExtensions are endings of private key and certificate store files that are never opened.
var secretFileExtensions = []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore"}

// projectStatusOutput is what project_status returns.
type projectStatusOutput struct {
	ProjectExists bool                                                   `json:"project_exists"`
	Goal          string                                                 `json:"goal,omitempty"`
	CurrentPhase  sharedmodels.ProjectPhase                              `json:"current_phase,omitempty"`
	Phases        map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord `json:"phases,omitempty"`
	BuildCostUSD  float64                                                `json:"build_cost_usd"`
	// LegacyBuildCostUSD was recorded by an older Forge; UnknownCostTokens have no known price. Neither is in BuildCostUSD.
	LegacyBuildCostUSD float64 `json:"legacy_build_cost_usd,omitempty"`
	UnknownCostTokens  int     `json:"unknown_cost_tokens,omitempty"`
	sharedmodels.CostQuality
	StoppedRun      *deploymodels.RunIndexEntry `json:"stopped_run,omitempty"`
	FrameworkLine   string                      `json:"framework_line,omitempty"`   // the signed framework next to the one in config.json
	FrameworkNotice string                      `json:"framework_notice,omitempty"` // config.json disagrees with the signed framework
	RunsError       string                      `json:"runs_error,omitempty"`       // why the runs could not be read
}

// projectStatus reports the phases of the project, or that there is none yet.
func (toolbox *Toolbox) projectStatus(_ context.Context, _ json.RawMessage, _ types.Prompter) (any, error) {
	state, err := toolbox.dependencies.PhaseService.CurrentState()
	var notFoundError *sharederrors.ErrProjectNotFound
	if errors.As(err, &notFoundError) {
		return projectStatusOutput{ProjectExists: false}, nil
	}
	if err != nil {
		return nil, err
	}
	// The runs are extra: runs that cannot be read are reported, they never hide the project's status.
	stoppedRun, runsError := toolbox.lastRunWhenStopped()
	output := projectStatusOutput{ProjectExists: true, Goal: state.Goal, CurrentPhase: state.Phase, Phases: state.Phases,
		BuildCostUSD: state.BuildCostUSD, LegacyBuildCostUSD: state.LegacyBuildCostUSD, UnknownCostTokens: state.UnknownCostTokens, CostQuality: state.CostQuality,
		StoppedRun: stoppedRun}
	if toolbox.dependencies.FrameworkChangeService != nil {
		output.FrameworkNotice = toolbox.dependencies.FrameworkChangeService.FrameworkNotice()
	}
	if lineSource, hasLine := toolbox.dependencies.FrameworkChangeService.(types.FrameworkStatusLineSource); hasLine {
		output.FrameworkLine = lineSource.FrameworkStatusLine()
	}
	if runsError != nil {
		toolbox.dependencies.Logger.Warn("the runs could not be read for project_status", "error", runsError)
		output.RunsError = runsError.Error()
	}
	return output, nil
}

// lastRunWhenStopped returns the newest run of the deployed workflow when Forge stopped it before it started, else nil.
func (toolbox *Toolbox) lastRunWhenStopped() (*deploymodels.RunIndexEntry, error) {
	if toolbox.dependencies.RunQueryService == nil {
		return nil, nil
	}
	newestRuns, err := toolbox.dependencies.RunQueryService.ListRuns(1)
	if err != nil || len(newestRuns) == 0 || newestRuns[0].Status != deploymodels.RunStatusRefused {
		return nil, err
	}
	return &newestRuns[0], nil
}

// startProjectArguments are the arguments of start_project.
type startProjectArguments struct {
	Goal          string                        `json:"goal"`
	ForgetAnswers []string                      `json:"forget_answers"`
	ChangeAnswers []requests.IntakeAnswerChange `json:"change_answers"`
}

// The texts start_project returns about a signed contract.
const (
	signedIntentUnchangedMessage = "The intent contract is signed; nothing to change. To change a requirement, call start_project with change_answers (it reopens the contract, which must then be signed again with sign_intent). Otherwise go on with the next phase the status shows."
	intentReopenedMessage        = "The signed intent contract was reopened for this change and is no longer signed. Its signed version is kept in .forge/" + intakemodels.PreviousSignedIntentFolder + "/. Research, design and build made from it are stale and run again. Next: show the person the new draft and call sign_intent; nothing after intake runs until it is signed again."
)

// signedIntentUnchangedOutput is what start_project returns for a signed contract when nothing was asked to change.
type signedIntentUnchangedOutput struct {
	Message string `json:"message"`
	Status  any    `json:"status"`
}

// intentReopenedOutput is what start_project returns when a change reopened the signed contract.
type intentReopenedOutput struct {
	Reopened bool                         `json:"reopened"`
	Next     string                       `json:"next"`
	Intent   *intakemodels.IntentContract `json:"intent"`
}

// startProject creates the project when it is missing and runs the intake interview. A change to a signed contract
// reopens it (the intake service decides); a signed contract with nothing to change only reports the status.
func (toolbox *Toolbox) startProject(ctx context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	var input startProjectArguments
	if err := decodeToolArguments("start_project", arguments, &input); err != nil {
		return nil, err
	}
	// The answer file of `forge -p --answers` alone decides every requirement, also those no question asks for.
	answersPath := prompteradapters.AnswerFilePath(prompter)
	if answersPath != "" && len(input.ChangeAnswers)+len(input.ForgetAnswers) > 0 {
		return nil, sharederrors.NewErrInvalidInput("change_answers", "the answers of this run come from "+answersPath+
			"; call start_project without change_answers and forget_answers, or tell the user to change that file")
	}
	// Check the whole request first, so a refused one does not even create the project.
	intakeRequest, err := intake.PrepareIntakeRequest(toolbox.dependencies.ConfigService, requests.IntakeRequest{
		Goal: input.Goal, ForgetAnswers: input.ForgetAnswers, ChangeAnswers: input.ChangeAnswers,
		AnswersPath: answersPath, AnswersFlagGiven: answersPath != ""})
	if err != nil {
		return nil, err
	}
	if err := toolbox.createProjectWhenMissing(ctx, input.Goal); err != nil {
		return nil, err
	}
	signedHash := toolbox.signedContentHash()
	intent, err := toolbox.dependencies.IntakeService.RunIntake(ctx, intakeRequest, prompter)
	var alreadySignedError *intakeerrors.ErrIntentAlreadySigned
	if errors.As(err, &alreadySignedError) {
		return toolbox.signedIntentUnchanged(ctx)
	}
	if signedHash == "" {
		return onlyOnSuccess(intent, err)
	}
	if err != nil {
		return nil, toolbox.withReopenNotice(signedHash, err)
	}
	return intentReopenedOutput{Reopened: true, Next: intentReopenedMessage, Intent: intent}, nil
}

// signedContentHash returns the content hash of intent.yaml when it carries a signature now, else "". A contract that
// cannot be read counts as not signed: the intake run that follows reports that failure itself.
func (toolbox *Toolbox) signedContentHash() string {
	if toolbox.dependencies.IntentService == nil {
		return ""
	}
	description, err := toolbox.dependencies.IntentService.DescribeIntent()
	if err != nil || description.Intent == nil || description.Intent.Signature == nil {
		return ""
	}
	return description.ContentHash
}

// withReopenNotice adds to an intake failure that the signed contract was reopened, when the run reopened it before it
// failed (a cancelled interview, a failed model call). A refusal leaves the contract signed and is returned unchanged,
// and an incomplete reopened draft already says it.
func (toolbox *Toolbox) withReopenNotice(signedHash string, err error) error {
	var incompleteDraft *intakeerrors.ErrIntakeDraftIncomplete
	if errors.As(err, &incompleteDraft) && incompleteDraft.SignedCopy != "" {
		return err
	}
	if toolbox.signedContentHash() != "" {
		return err
	}
	signedCopy := ".forge/" + intakemodels.PreviousSignedIntentFolder + "/" + signedHash + ".yaml"
	return agenterrors.NewErrIntentReopenUnfinished(signedCopy, err)
}

// signedIntentUnchanged reports that the signed contract stays as it is, with the project's status.
func (toolbox *Toolbox) signedIntentUnchanged(ctx context.Context) (any, error) {
	status, err := toolbox.projectStatus(ctx, nil, nil)
	if err != nil {
		return nil, err
	}
	return signedIntentUnchangedOutput{Message: signedIntentUnchangedMessage, Status: status}, nil
}

// createProjectWhenMissing runs forge init in the project folder when there is no project yet.
func (toolbox *Toolbox) createProjectWhenMissing(ctx context.Context, goal string) error {
	_, err := toolbox.dependencies.PhaseService.CurrentState()
	var notFoundError *sharederrors.ErrProjectNotFound
	if !errors.As(err, &notFoundError) {
		return err
	}
	request := requests.InitProjectRequest{Name: ProjectNameOfFolder(toolbox.settings.ProjectDirectory), Goal: goal}
	if err := request.Validate(); err != nil {
		return err
	}
	_, err = toolbox.dependencies.ProjectService.InitProject(ctx, request)
	return err
}

// showIntent returns the saved intent and whether its signature still matches.
func (toolbox *Toolbox) showIntent(_ context.Context, _ json.RawMessage, _ types.Prompter) (any, error) {
	return onlyOnSuccess(toolbox.dependencies.IntentService.DescribeIntent())
}

// signIntent asks the user to confirm the intent, then signs it. A contract that is signed already has nothing to
// confirm: only a framework changed in config.json is asked about, with the question every stage asks.
func (toolbox *Toolbox) signIntent(ctx context.Context, _ json.RawMessage, prompter types.Prompter) (any, error) {
	intent, err := toolbox.dependencies.IntentService.GetIntent()
	if err != nil {
		return nil, err
	}
	isSignedAlready, err := toolbox.isSignedAndUnchanged(intent)
	if err != nil {
		return nil, err
	}
	signRequest := requests.SignIntentRequest{SignedBy: requests.DefaultSignerName, Prompter: prompter}
	if isSignedAlready {
		if err := toolbox.checkFramework(ctx, prompter); err != nil {
			return nil, err
		}
		return onlyOnSuccess(toolbox.dependencies.IntakeService.SignIntent(ctx, signRequest))
	}
	shownFramework, isFromLogin, err := intake.FrameworkToSign(toolbox.dependencies.FrameworkChangeService, intent)
	if err != nil {
		return nil, err
	}
	question := signIntentConfirmQuestion(shownFramework, isFromLogin, toolbox.dependencies.PhaseService)
	answer, err := prompter.Ask(question)
	if err != nil {
		return nil, err
	}
	if number, isChange := prompterDifficultyChange(prompter, answer); isChange {
		return toolbox.signIntentWithDifficulty(ctx, signRequest, shownFramework, number)
	}
	if !isSignIntentConfirmed(answer) {
		return "the user did not sign the intent; ask what they want to change", nil
	}
	// The yes covers the framework the question named, and only that one (D89, F1).
	signRequest.ConfirmedFramework = shownFramework
	return onlyOnSuccess(toolbox.dependencies.IntakeService.SignIntent(ctx, signRequest))
}

// signIntentConfirmQuestion builds the sign confirmation question with the framework and difficulty lines.
func signIntentConfirmQuestion(shownFramework string, isFromLogin bool, phaseService types.PhaseService) sharedmodels.Question {
	question := sharedmodels.Question{
		ID:          signIntentQuestionID,
		Kind:        sharedmodels.QuestionKindConfirm,
		Text:        "Sign the intent contract in .forge/intent.yaml and start research?",
		Why:         shared.FrameworkSignLine(shownFramework, isFromLogin) + ". Signing fixes what Forge will build. Everything after this is checked against it.",
		Default:     sharedmodels.ConfirmAnswerNo,
		Recommended: sharedmodels.ConfirmAnswerYes,
	}
	if phaseService != nil {
		if state, stateError := phaseService.CurrentState(); stateError == nil && state != nil && state.Difficulty != nil {
			question.Why += "\n" + intake.FormatComplexity(state.Difficulty)
		}
	}
	return question
}

// prompterDifficultyChange returns the "use N" number when a person typed it, never from a scripted prompter.
func prompterDifficultyChange(prompter types.Prompter, answer sharedmodels.Answer) (int, bool) {
	if !prompteradapters.AsksPerson(prompter) {
		return 0, false
	}
	return intake.ParseUseDifficulty(answer.Values)
}

// isSignIntentConfirmed reports whether the answer is exactly yes.
func isSignIntentConfirmed(answer sharedmodels.Answer) bool {
	return len(answer.Values) > 0 && answer.Values[0] == sharedmodels.ConfirmAnswerYes
}

// signIntentWithDifficulty saves the user's new difficulty number, then signs for the framework the question named.
func (toolbox *Toolbox) signIntentWithDifficulty(ctx context.Context, signRequest requests.SignIntentRequest, shownFramework string, number int) (any, error) {
	if toolbox.dependencies.PhaseService != nil {
		if err := intake.SetUserDifficulty(toolbox.dependencies.PhaseService, number); err != nil {
			return nil, err
		}
	}
	// The yes covers the framework the question named, and only that one (D89, F1).
	signRequest.ConfirmedFramework = shownFramework
	return onlyOnSuccess(toolbox.dependencies.IntakeService.SignIntent(ctx, signRequest))
}

// isSignedAndUnchanged reports whether the contract carries a signature that still matches its content.
func (toolbox *Toolbox) isSignedAndUnchanged(intent *intakemodels.IntentContract) (bool, error) {
	if intent.Signature == nil {
		return false, nil
	}
	description, err := toolbox.dependencies.IntentService.DescribeIntent()
	return description.SignatureMatches, err
}

// runResearchArguments are the arguments of run_research.
type runResearchArguments struct {
	FromScratch bool `json:"from_scratch"`
}

// runResearchOutput is what run_research returns when every step worked. The counts and next come before the gap
// analysis, so a long analysis cut at maxToolResultLength still tells the agent what to call next (D1739).
type runResearchOutput struct {
	FacetsDone                  bool              `json:"facets_done"`
	ClaimsSaved                 int               `json:"claims_saved"`
	ClaimsTheJudgeCouldNotCheck int               `json:"claims_the_judge_could_not_check"`
	Next                        string            `json:"next"`
	GapAnalysis                 types.GapAnalysis `json:"gap_analysis"`
}

// RunResearch runs the facets, checks every quote not checked yet and analyses the gaps. A failure says which step
// failed, what is already done and how to retry without starting over.
func (toolbox *Toolbox) RunResearch(ctx context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	// 1. Read the arguments.
	var input runResearchArguments
	if err := decodeToolArguments("run_research", arguments, &input); err != nil {
		return nil, err
	}

	// 2. Starting over throws away paid research: ask the person first; a "no" changes nothing.
	if input.FromScratch {
		confirmed, err := toolbox.confirmResearchFromScratch(prompter)
		if err != nil {
			return nil, err
		}
		if !confirmed {
			return ResearchKeptResult, nil
		}
	}

	// 3. Mark research as running; wipe the facets only after a "yes". These errors come before any research step,
	//    so they are returned as they are (spec D10).
	intent, err := toolbox.startResearch(ctx, input.FromScratch, prompter)
	if err != nil {
		return nil, err
	}

	// 4. Run the facets not finished yet (none when all are done, so a retry costs no researcher call).
	if err := research.RunFocusedOrFacets(shared.WithPrompter(shared.WithPersonRequest(ctx, prompteradapters.AsksPerson(prompter)), prompter),
		toolbox.dependencies.FocusedResearcherService, toolbox.dependencies.ResearchFacetService, intent); err != nil {
		return nil, agenterrors.NewErrResearchStepFailed(false, 0, researchStepFacets, RetryFacetsAdvice, err)
	}

	// 5. Check the quotes of the claims not checked yet; each checked claim is already saved.
	claimsSaved, claimsTheJudgeCouldNotCheck, err := toolbox.verifyUnverifiedClaims(ctx)
	if err != nil {
		return nil, agenterrors.NewErrResearchStepFailed(true, claimsSaved, researchStepQuoteCheck, quoteCheckAdvice(err), err)
	}

	// 6. Analyse the gaps on the verified claims. Refresh only after a confirmed "yes": ResetFacets does not delete
	//    gaps.json, so without a refresh the old analysis would come back.
	gapAnalysis, err := toolbox.dependencies.GapService.LoadOrAnalyzeGaps(ctx, input.FromScratch)
	if err != nil {
		return nil, agenterrors.NewErrResearchStepFailed(true, claimsSaved, researchStepGapAnalysis, gapAnalysisAdvice(err), err)
	}

	// 7. Say what is done and what comes next.
	output := runResearchOutput{FacetsDone: true, ClaimsSaved: claimsSaved, ClaimsTheJudgeCouldNotCheck: claimsTheJudgeCouldNotCheck,
		Next: ResearchDoneNext, GapAnalysis: gapAnalysis}
	return stageOutput{shown: output, fullResultFile: toolbox.gapsFile()}, nil
}

// gapsFile is the project file that holds every gap.
func (toolbox *Toolbox) gapsFile() string {
	return forgeFolderPrefix + researchrepositories.GapsLocation(toolbox.dependencies.ResearchRepository)
}

// confirmResearchFromScratch asks the person whether to forget all research; true only on "yes".
func (toolbox *Toolbox) confirmResearchFromScratch(prompter types.Prompter) (bool, error) {
	claims, err := toolbox.dependencies.ResearchRepository.FindClaims()
	if err != nil {
		return false, err
	}
	question := sharedmodels.Question{
		ID:          researchFromScratchQuestionID,
		Kind:        sharedmodels.QuestionKindConfirm,
		Text:        fmt.Sprintf(researchFromScratchQuestion, len(claims)),
		Why:         researchFromScratchWhy,
		Default:     sharedmodels.ConfirmAnswerNo,
		Recommended: sharedmodels.ConfirmAnswerNo,
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		return false, err
	}
	return len(answer.Values) > 0 && answer.Values[0] == sharedmodels.ConfirmAnswerYes, nil
}

// startResearch makes sure the picked framework has a Python to run on, marks research as running, wipes the facets
// when the person confirmed starting over, and loads the signed intent the facets research.
func (toolbox *Toolbox) startResearch(ctx context.Context, fromScratch bool, prompter types.Prompter) (*intakemodels.IntentContract, error) {
	if err := research.GuardResearchCanStart(ctx, toolbox.dependencies.ProductPythonGuard, toolbox.dependencies.IntentService, prompter); err != nil {
		return nil, err
	}
	if err := toolbox.dependencies.PhaseService.StartPhase(sharedmodels.PhaseResearch); err != nil {
		return nil, err
	}
	if fromScratch {
		if err := toolbox.dependencies.ResearchFacetService.ResetFacets(); err != nil {
			return nil, err
		}
	}
	return toolbox.dependencies.IntentService.GetIntent()
}

// verifyUnverifiedClaims sends every claim not checked yet to the quote verifier. It reports how many claims are
// saved (every line of claims.jsonl) and how many the judge could not check.
func (toolbox *Toolbox) verifyUnverifiedClaims(ctx context.Context) (claimsSaved int, claimsTheJudgeCouldNotCheck int, err error) {
	claims, err := toolbox.dependencies.ResearchRepository.FindClaims()
	if err != nil {
		return 0, 0, err
	}
	unverifiedClaims := []researchmodels.Claim{}
	for _, claim := range claims {
		if claim.Status == "" || claim.Status == researchmodels.ClaimStatusUnverified {
			unverifiedClaims = append(unverifiedClaims, claim)
		}
	}
	if len(unverifiedClaims) == 0 {
		return len(claims), 0, nil
	}
	checkedClaims, err := toolbox.dependencies.QuoteVerifierService.VerifyClaims(ctx, unverifiedClaims)
	if err != nil {
		return len(claims), 0, err
	}
	return len(claims), countClaimsTheJudgeCouldNotCheck(checkedClaims), nil
}

// countClaimsTheJudgeCouldNotCheck counts the claims left unverified because the judge failed.
func countClaimsTheJudgeCouldNotCheck(claims []researchmodels.Claim) int {
	count := 0
	for _, claim := range claims {
		if claim.UncheckedReason == researchmodels.ClaimUncheckedReasonJudgeError {
			count++
		}
	}
	return count
}

// quoteCheckAdvice tells the agent how to go on after the quote check failed.
func quoteCheckAdvice(err error) string {
	var abortedError *researcherrors.ErrQuoteVerificationAborted
	if errors.As(err, &abortedError) {
		return QuoteCheckStoppedAdvice
	}
	return RetryWithoutFromScratchAdvice
}

// gapAnalysisAdvice tells the agent how to go on after the gap analysis failed: a judge outage needs the judge
// fixed, and no verified claim at all needs the person's decision.
func gapAnalysisAdvice(err error) string {
	var noVerifiedClaimsError *researcherrors.ErrNoVerifiedClaims
	if !errors.As(err, &noVerifiedClaimsError) {
		return RetryWithoutFromScratchAdvice
	}
	if noVerifiedClaimsError.ClaimsJudgeCouldNotCheck > 0 {
		return JudgeFailedAdvice
	}
	return NoVerifiedClaimsAdvice
}

// decideGaps lets the user decide every gap, which completes research.
func (toolbox *Toolbox) decideGaps(_ context.Context, _ json.RawMessage, prompter types.Prompter) (any, error) {
	if err := toolbox.dependencies.GapService.DecideGaps(prompter); err != nil {
		return nil, err
	}
	gaps, err := toolbox.dependencies.GapService.LoadSavedGaps()
	if err != nil {
		return nil, err
	}
	return stageOutput{shown: gaps, fullResultFile: toolbox.gapsFile()}, nil
}

// runDesignArguments are the arguments of run_design.
type runDesignArguments struct {
	Variants int    `json:"variants"`
	Guidance string `json:"guidance"`
}

// runDesign proposes variants and lets the user pick one. A design that failed after its variants were checked shows
// them next to the error.
func (toolbox *Toolbox) runDesign(ctx context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	var input runDesignArguments
	if err := decodeToolArguments("run_design", arguments, &input); err != nil {
		return nil, err
	}
	variantCount := input.Variants
	if variantCount < minDesignVariantCount || variantCount > maxDesignVariantCount {
		variantCount = defaultDesignVariantCount
	}
	if len([]rune(input.Guidance)) > maxDesignGuidanceLength {
		return nil, agenterrors.NewErrInvalidToolArguments("run_design", sharederrors.NewErrInvalidInput("guidance", fmt.Sprintf("must be at most %d characters", maxDesignGuidanceLength)))
	}
	outcome, err := toolbox.dependencies.DesignService.RunDesign(shared.WithDesignGuidance(ctx, input.Guidance), variantCount, prompter)
	if err != nil && len(outcome.Variants) == 0 {
		return nil, err
	}
	shown := designmappers.ToDesignResultDTO(outcome)
	return stageOutput{shown: shown, fullResultFile: shown.SpecPath}, err
}

// repairSpecArguments is the strict decode of repair_spec: reason and changes only, never a path.
type repairSpecArguments struct {
	Reason  string          `json:"reason"`
	Changes json.RawMessage `json:"changes"`
}

// repairSpecToolName is the name of the tool that changes a saved design a little.
const repairSpecToolName = "repair_spec"

// repairNeedsPersonNextStep tells the model what to do when no person is there to confirm its design change.
const repairNeedsPersonNextStep = "Nothing was saved. Only a person in the forge chat can confirm a design change; the answer file and ask_user cannot. Do not call repair_spec or run_design for this again in this run. End your turn: show the person this change and say that they can go on with forge --continue. When the person goes on in the chat, call repair_spec once more with this change, and Forge asks them"

// repairSpec asks the design service to apply a small checked patch after showing the difference and asking yes.
func (toolbox *Toolbox) repairSpec(ctx context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	var input repairSpecArguments
	decoder := json.NewDecoder(strings.NewReader(string(arguments)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return nil, agenterrors.NewErrInvalidToolArguments(repairSpecToolName, err)
	}
	if err := requireJSONEOF(decoder); err != nil {
		return nil, agenterrors.NewErrInvalidToolArguments(repairSpecToolName, err)
	}
	if err := validateRepairSpecChanges(input.Changes); err != nil {
		return nil, agenterrors.NewErrInvalidToolArguments(repairSpecToolName, err)
	}
	patchJSON := []byte(`{"changes":` + string(input.Changes) + `}`)
	if toolbox.dependencies.DesignService == nil {
		return nil, sharederrors.NewErrInvalidInput(repairSpecToolName, "the design service is not configured")
	}
	outcome, err := toolbox.dependencies.DesignService.RepairSpec(ctx, types.SpecRepairRequest{Reason: input.Reason, PatchJSON: patchJSON}, prompter)
	if err == nil && outcome.NeedsConfirmation {
		outcome.NextStep = repairNeedsPersonNextStep
		return stageOutput{shown: outcome, blockedBy: designerrors.NewErrSpecChangeNotConfirmed("the change that repair_spec proposed")}, nil
	}
	return onlyOnSuccess(outcome, err)
}

// repairSpecChange is the strict shape of one step-5 patch operation accepted from the model.
type repairSpecChange struct {
	Op    string          `json:"op"`
	Node  json.RawMessage `json:"node"`
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
	From  string          `json:"from"`
	To    string          `json:"to"`
}

// validateRepairSpecChanges refuses a change with any field besides the six step-5 operations, so no path can pass.
func validateRepairSpecChanges(raw json.RawMessage) error {
	if len(raw) == 0 {
		return errors.New("changes is required")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var rawChanges []json.RawMessage
	if err := decoder.Decode(&rawChanges); err != nil {
		return err
	}
	if err := requireJSONEOF(decoder); err != nil {
		return err
	}
	for _, rawChange := range rawChanges {
		changeDecoder := json.NewDecoder(bytes.NewReader(rawChange))
		changeDecoder.DisallowUnknownFields()
		var change repairSpecChange
		if err := changeDecoder.Decode(&change); err != nil {
			return agenterrors.NewErrInvalidSpecChange(design.PatchChangeFields, err)
		}
		if err := requireJSONEOF(changeDecoder); err != nil {
			return err
		}
		if !isRepairSpecOperation(change.Op) {
			return errors.New("op must be set, remove, add_node, remove_node, add_edge or remove_edge")
		}
	}
	return nil
}

// requireJSONEOF accepts only whitespace after the decoded JSON value.
func requireJSONEOF(decoder *json.Decoder) error {
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("text after the JSON object")
		}
		return err
	}
	return nil
}

// isRepairSpecOperation reports whether op is one of the six step-5 patch operations.
func isRepairSpecOperation(op string) bool {
	for _, allowed := range []string{"set", "remove", "add_node", "remove_node", "add_edge", "remove_edge"} {
		if op == allowed {
			return true
		}
	}
	return false
}

// showSpec returns the whole picked spec, not a DTO: repair_spec needs the blocks and settings of every step.
func (toolbox *Toolbox) showSpec(_ context.Context, _ json.RawMessage, _ types.Prompter) (any, error) {
	description, err := toolbox.dependencies.SpecService.DescribeSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil, err
	}
	return stageOutput{shown: description, fullResultFile: forgeFolderPrefix + designmodels.DefaultSpecPath}, nil
}

// lintSpec runs the L0 rules on the picked spec. A failed lint returns its findings next to the error.
func (toolbox *Toolbox) lintSpec(_ context.Context, _ json.RawMessage, _ types.Prompter) (any, error) {
	report, err := toolbox.dependencies.SpecLintService.LintSpec(designmodels.DefaultSpecPath)
	if err != nil && len(report.Findings) == 0 {
		return nil, err
	}
	shown := designmappers.ToLintReportDTO(report)
	shown.SpecPath = forgeFolderPrefix + designmodels.DefaultSpecPath
	return stageOutput{shown: shown}, err
}

// showDiagram returns the Mermaid flowchart of the picked spec.
func (toolbox *Toolbox) showDiagram(_ context.Context, _ json.RawMessage, _ types.Prompter) (any, error) {
	diagram, err := toolbox.dependencies.SpecDiagramService.RenderDiagram(types.SpecDiagramOptions{})
	if err != nil {
		return nil, err
	}
	return diagram.Source, nil
}

// runBuild builds the workflow from the picked spec. It first asks, once per project, whether the packages of a Python
// product may be installed; after a no the product is built but not run.
func (toolbox *Toolbox) runBuild(ctx context.Context, _ json.RawMessage, prompter types.Prompter) (any, error) {
	// The build can refuse before it starts when the design has not passed. Check that first, so nobody is asked to
	// install packages for a build that cannot start.
	state, err := toolbox.dependencies.PhaseService.CurrentState()
	if err != nil {
		return nil, err
	}
	if err := shared.GuardPhaseCanStart(state, sharedmodels.PhaseBuild); err != nil {
		return nil, err
	}
	if stopped, output, err := toolbox.confirmHandEditedSpec(ctx, prompter); stopped {
		return output, err
	}
	if err := build.AskBeforeBuild(ctx, toolbox.dependencies.ProductEnvironmentService, toolbox.dependencies.IntentService, prompter); err != nil {
		return nil, err
	}
	if prompter != nil {
		ctx = shared.WithPrompter(ctx, prompter)
	}
	result, err := toolbox.dependencies.BuildService.Build(ctx)
	var notRunError *builderrors.ErrBuiltNotRun
	if errors.As(err, &notRunError) {
		return stageOutput{shown: buildmappers.ToBuildToolDTO(result, notRunError.Error()), blockedBy: notRunError}, nil
	}
	// A build that stopped before it started has no status, so it has no result to show.
	if err != nil && result.Status == "" {
		return nil, err
	}
	return stageOutput{shown: buildmappers.ToBuildToolDTO(result, "")}, err
}

// confirmHandEditedSpec checks a hand edit of spec.yaml before a stage runs. A person is asked once. The stage stops
// when it returns true, with either an error or the text for the model, which counts as blocked.
func (toolbox *Toolbox) confirmHandEditedSpec(ctx context.Context, prompter types.Prompter) (bool, any, error) {
	if toolbox.dependencies.DesignService == nil {
		return false, nil, nil
	}
	outcome, err := toolbox.dependencies.DesignService.ConfirmHandEditedSpec(ctx, prompter)
	if err != nil {
		return true, nil, err
	}
	if !outcome.Changed {
		return false, nil, nil
	}
	if outcome.Confirmed {
		return false, nil, nil
	}
	message := "spec.yaml was changed by hand. Here is the difference:\n" + outcome.Diff
	if outcome.NeedsConfirmation {
		message += "\nNo person is here to confirm it; the stage stopped. Ask the user to say yes, or use repair_spec in the chat."
	} else {
		message += "\nThe user did not accept the hand-edited design; the stage stopped."
	}
	return true, stageOutput{shown: message, blockedBy: designerrors.NewErrSpecChangeNotConfirmed("the hand edit of spec.yaml")}, nil
}

// checkSecrets writes .env and .env.example when they are missing and lists the empty secrets.
func (toolbox *Toolbox) checkSecrets(_ context.Context, _ json.RawMessage, _ types.Prompter) (any, error) {
	return onlyOnSuccess(toolbox.dependencies.SecretEnvFileService.PrepareSecretEnvFiles())
}

// runVerify runs the ladder and lets the fix loop repair it within its budget. The chat's prompter lets
// Forge ask after two failed repairs whether to raise thinking. A loop that gave up with a blocked report is a normal
// result for the model; every other failure is an error with the report next to it.
func (toolbox *Toolbox) runVerify(ctx context.Context, _ json.RawMessage, prompter types.Prompter) (any, error) {
	if stopped, output, err := toolbox.confirmHandEditedSpec(ctx, prompter); stopped {
		return output, err
	}
	if err := toolbox.offerN8nImage(ctx, prompter); err != nil {
		return nil, err
	}
	outcome, err := toolbox.dependencies.FixLoopService.RunFixLoop(ctx, types.FixLoopRequest{
		Verify: requests.VerifyRequest{}, MaxTries: verify.UseConfiguredFixTries, Prompter: prompter,
	})
	verified := outcome.Verify
	if err != nil && verified.Report == nil && outcome.Blocked == nil {
		return nil, err
	}
	reportDTO := verifymappers.ToVerifyToolReportDTO(verified.Report, verified.ReportPath, verified.HTMLReportPath, verified.GateRecorded)
	output := stageOutput{shown: verifydtos.VerifyToolDTO{
		Blocked: verifymappers.ToBlockedReportDTO(outcome.Blocked, outcome.BlockedReportPath), VerifyReportDTO: reportDTO}}
	if reportDTO != nil {
		output.fullResultFile = reportDTO.ReportPath
	}
	if outcome.Blocked != nil {
		output.blockedBy = err
		return output, nil
	}
	if err != nil {
		return output, agenterrors.NewErrStageFailed(textWithoutReportPath(err.Error(), verified.ReportPath), err)
	}
	return output, nil
}

// textWithoutReportPath takes the path of a saved report out of an error text. The path is new in every run and is in
// the result anyway, so without it the same failure has the same text.
func textWithoutReportPath(errorText string, reportPath string) string {
	if reportPath == "" {
		return errorText
	}
	errorText = strings.ReplaceAll(errorText, " (report: "+reportPath+")", "")
	return strings.ReplaceAll(errorText, reportPath, "the report")
}

// offerN8nImage lets the person download the pinned n8n image before an n8n workflow is verified or simulated, so
// its checks can run; nothing happens when the service is not wired.
func (toolbox *Toolbox) offerN8nImage(ctx context.Context, prompter types.Prompter) error {
	if toolbox.dependencies.N8nImageService == nil {
		return nil
	}
	return toolbox.dependencies.N8nImageService.OfferImageDownload(ctx, prompter)
}

// runSimulationArguments are the arguments of run_simulation.
type runSimulationArguments struct {
	Window string `json:"window"`
	Faults *bool  `json:"faults"`
}

// runSimulation simulates the workflow on a virtual clock. A simulation that failed names its failed checks and shows
// its result next to the error.
func (toolbox *Toolbox) runSimulation(ctx context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	if stopped, output, err := toolbox.confirmHandEditedSpec(ctx, prompter); stopped {
		return output, err
	}
	var input runSimulationArguments
	if err := decodeToolArguments("run_simulation", arguments, &input); err != nil {
		return nil, err
	}
	if err := toolbox.offerN8nImage(ctx, prompter); err != nil {
		return nil, err
	}
	request := requests.SimulateRequest{Window: defaultSimulationWindow, Faults: true, Seed: simulate.DefaultSimulationSeed}
	if strings.TrimSpace(input.Window) != "" {
		request.Window = strings.TrimSpace(input.Window)
		request.ExplicitWindow = true
	}
	if input.Faults != nil {
		request.Faults = *input.Faults
	}
	if err := request.Validate(); err != nil {
		return nil, err
	}
	run, err := toolbox.dependencies.SimulationService.SimulatePhase(ctx, request)
	if run == nil {
		return nil, err
	}
	shown := simulatemappers.ToSimulationToolDTO(run)
	output := stageOutput{shown: shown, fullResultFile: shown.ResultPath}
	if err != nil {
		return output, agenterrors.NewErrStageFailed(simulationFailureText(err, run), err)
	}
	return output, nil
}

// runIDPattern finds the id of a simulation and of each virtual run in it, such as run-20261222T100000-abc123.
var runIDPattern = regexp.MustCompile(`run-\d{8}T\d{6}-[0-9a-f]+`)

// simulationFailureText is the simulation's error followed by its failed checks, at most maxNamedFailedChecks of them.
// Run ids are left out: they are new in every simulation and are in the result anyway.
func simulationFailureText(err error, run *verifymodels.SimulationRun) string {
	failedChecks := []string{}
	for _, assertion := range run.Assertions {
		if assertion.Status != sharedmodels.CheckStatusFail {
			continue
		}
		failedChecks = append(failedChecks, fmt.Sprintf("- %s: %s; observed: %s; %s", assertion.ID, ShortenToOneLine(assertion.Text, maxFailedCheckTextLength),
			ShortenToOneLine(assertion.Observed, maxFailedCheckTextLength), ShortenToOneLine(assertion.Message, maxFailedCheckTextLength)))
	}
	text := err.Error()
	if len(failedChecks) > 0 {
		namedChecks := failedChecks[:min(len(failedChecks), maxNamedFailedChecks)]
		text += "\nFailed checks:\n" + strings.Join(namedChecks, "\n")
	}
	if len(failedChecks) > maxNamedFailedChecks {
		text += fmt.Sprintf("\n- and %d more", len(failedChecks)-maxNamedFailedChecks)
	}
	text = strings.ReplaceAll(text, "simulation "+run.RunID+" ", "the simulation ")
	return runIDPattern.ReplaceAllString(text, "<run id>")
}

// collectAcceptanceArguments are the arguments of collect_acceptance.
type collectAcceptanceArguments struct {
	SimulationRunID string `json:"simulation_run_id"`
}

// collectAcceptance lets the user rate sample outputs of a simulation.
func (toolbox *Toolbox) collectAcceptance(ctx context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	var input collectAcceptanceArguments
	if err := decodeToolArguments("collect_acceptance", arguments, &input); err != nil {
		return nil, err
	}
	simulationRunID := strings.TrimSpace(input.SimulationRunID)
	if simulationRunID == "" {
		latestRun, err := toolbox.dependencies.SimulationService.FindLatestSimulation()
		if err != nil {
			return nil, err
		}
		simulationRunID = latestRun.RunID
	}
	return onlyOnSuccess(toolbox.dependencies.AcceptanceService.CollectAcceptance(ctx, simulationRunID, prompter))
}

// reportOutput is what render_report returns: where the report is, and whether every stage worked for the signed
// framework.
type reportOutput struct {
	types.RenderedReportFile
	FrameworkChain    string `json:"framework_chain,omitempty"`
	IsFrameworkProven bool   `json:"framework_proven"`
}

// renderReport writes the HTML report of the latest verify run and adds the framework check of every stage. The report
// is a stage itself: without a passing check at its start nothing is written, and without one at its end it is an error.
func (toolbox *Toolbox) renderReport(ctx context.Context, _ json.RawMessage, prompter types.Prompter) (any, error) {
	if stopped, output, err := toolbox.confirmHandEditedSpec(ctx, prompter); stopped {
		return output, err
	}
	changeService := toolbox.dependencies.FrameworkChangeService
	// 1. Check the framework before anything is written.
	if err := intake.GuardStage(ctx, changeService, prompter, intake.FrameworkStageReport, intake.FrameworkCheckStart); err != nil {
		return nil, err
	}
	// 2. Write the report.
	report, err := toolbox.dependencies.ReportRenderService.RenderReportFile(types.ReportRenderOptions{})
	if err != nil {
		return nil, err
	}
	// 3. Check again, because the product could change while the report was written.
	if err := intake.GuardStage(ctx, changeService, nil, intake.FrameworkStageReport, intake.FrameworkCheckEnd); err != nil {
		return nil, err
	}
	// 4. Show the checks of every stage next to the report.
	output := reportOutput{RenderedReportFile: report}
	chainSource, hasChain := changeService.(intake.FrameworkChainSource)
	if !hasChain {
		return output, nil
	}
	chain, err := chainSource.FrameworkChain()
	if err != nil {
		return nil, err
	}
	output.FrameworkChain, output.IsFrameworkProven = chain.Text, chain.IsDone
	return output, nil
}

// readProjectFileArguments are the arguments of read_project_file. Offset and limit are optional; 0 means not given.
type readProjectFileArguments struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// ReadProjectFile reads one text file inside the project, never a secret file and never outside the folder. A
// small file comes back whole; a long one, or a read with offset or limit, comes back as a line window. The .env
// values in Forge's own files are hidden, because the text goes into the model's prompt.
func (toolbox *Toolbox) ReadProjectFile(_ context.Context, arguments json.RawMessage, _ types.Prompter) (any, error) {
	var input readProjectFileArguments
	if err := decodeToolArguments(readProjectFileToolName, arguments, &input); err != nil {
		return nil, err
	}
	offset, limit, err := boundedLineWindow(input.Offset, input.Limit)
	if err != nil {
		return nil, err
	}
	absolutePath, err := guardProjectFilePath(toolbox.settings.ProjectDirectory, input.Path)
	if err != nil {
		return nil, err
	}
	absolutePath, err = guardLinkTarget(toolbox.settings.ProjectDirectory, input.Path, absolutePath)
	if err != nil {
		return nil, err
	}
	secretTexts, err := toolbox.envValuesToHideIn(absolutePath)
	if err != nil {
		return nil, err
	}
	textFile := projectTextFile{requestedPath: input.Path, realPath: absolutePath, secretTexts: secretTexts}
	isWholeFileAsked := input.Offset == 0 && input.Limit == 0
	if isWholeFileAsked {
		return onlyOnSuccess(readWholeFileOrFirstLines(textFile))
	}
	return onlyOnSuccess(readLineWindow(textFile, offset, limit))
}

// errNotARegularFile and errUnreadableFile are the reasons the model sees; they never name a path on this computer.
var (
	errNotARegularFile = errors.New("it is not a regular file")
	errUnreadableFile  = errors.New("it does not exist or cannot be read")
)

// readTextFileStart reads at most MaxProjectFileBytes+1 bytes of a text file.
func readTextFileStart(absolutePath string) ([]byte, error) {
	file, _, err := openTextFile(absolutePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, MaxProjectFileBytes+1))
	if err != nil {
		return nil, errUnreadableFile
	}
	return content, nil
}

// openRegularFile opens a regular file and returns its size. A pipe or device is refused before it is opened,
// because reading one could block the turn forever.
func openRegularFile(absolutePath string) (*os.File, int64, error) {
	information, err := os.Lstat(absolutePath)
	if err != nil {
		return nil, 0, errUnreadableFile
	}
	if !information.Mode().IsRegular() {
		return nil, 0, errNotARegularFile
	}
	file, err := os.Open(absolutePath)
	if err != nil {
		return nil, 0, errUnreadableFile
	}
	return file, information.Size(), nil
}

// askUserArguments are the arguments of ask_user.
type askUserArguments struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	AskAgain bool     `json:"ask_again"`
}

// KeyTypedAsAnswerResult is the result of ask_user when the person typed a key or a password. Every tool result goes to the
// model provider with every later call, so the answer itself is left out.
const KeyTypedAsAnswerResult = "The person's answer looks like it holds a key or a password. It was not kept and you do not see it, " +
	"because secrets belong in the file .env, never in chat. Tell the person to write the value into .env in the project folder. " +
	"If you still need an answer without a secret, ask again."

// askUser asks the user one question through the prompter and returns the answer, unless the answer holds a key.
func (toolbox *Toolbox) askUser(_ context.Context, arguments json.RawMessage, prompter types.Prompter) (any, error) {
	var input askUserArguments
	if err := decodeToolArguments("ask_user", arguments, &input); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Question) == "" {
		return nil, agenterrors.NewErrInvalidToolArguments("ask_user", sharederrors.NewErrInvalidInput("question", "must not be blank"))
	}
	// 1. The same question answered before is not asked again: the saved answer is returned.
	savedAnswer, isSaved, err := toolbox.findReusableAnswer(input)
	if err != nil {
		return nil, err
	}
	if isSaved {
		return strings.Join(savedAnswer.Values, ", ") + savedAnswerNotice, nil
	}
	// 2. Ask, then save the answer. A failed save is logged, never a reason to lose the answer the user just gave.
	answer, err := prompter.Ask(askUserQuestion(input))
	if err != nil {
		return nil, err
	}
	toolbox.rememberAskUserAnswer(input.Question, answer.Values)
	// 3. A key never goes to the model: it would be sent to the provider with every later call.
	answerText := strings.Join(answer.Values, ", ")
	if shared.HoldsKeyValue(answerText) {
		toolbox.dependencies.Logger.Warn("left out an ask_user answer that looks like it holds a secret")
		return KeyTypedAsAnswerResult, nil
	}
	return answerText, nil
}

// findReusableAnswer finds the saved answer to the same question, unless the model asks again on purpose. Every
// question with options also takes a typed answer, so a saved answer is reused even when it is none of today's
// options: the person already answered this question. An answer with a key, saved by an older Forge, is not reused.
func (toolbox *Toolbox) findReusableAnswer(input askUserArguments) (intakemodels.SavedAnswer, bool, error) {
	if input.AskAgain {
		return intakemodels.SavedAnswer{}, false, nil
	}
	savedAnswer, isSaved, err := toolbox.dependencies.SavedAnswerService.FindAnswerToQuestion(input.Question)
	if err != nil || shared.HoldsKeyValue(strings.Join(savedAnswer.Values, ", ")) {
		return intakemodels.SavedAnswer{}, false, err
	}
	return savedAnswer, isSaved, nil
}

// rememberAskUserAnswer saves the answer to .forge/answers.json. An answer to a question that mentions a credential is
// never written down. The answer service refuses an answer that holds a key, and then forgets the answer it replaces. A
// failed save is only logged.
func (toolbox *Toolbox) rememberAskUserAnswer(questionText string, values []string) {
	if shared.AsksForCredential(questionText) {
		return
	}
	savedAnswer := intakemodels.SavedAnswer{Question: questionText, Values: values}
	if err := toolbox.dependencies.SavedAnswerService.RememberAnswer(savedAnswer); err != nil {
		toolbox.dependencies.Logger.Warn("could not save the ask_user answer", "error", err)
	}
}

// containsText reports whether the texts hold the wanted text exactly.
func containsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}

// askUserQuestion builds a single-choice question when options are given, a free-text one otherwise.
func askUserQuestion(input askUserArguments) sharedmodels.Question {
	question := sharedmodels.Question{ID: askUserQuestionID, Text: input.Question, Kind: sharedmodels.QuestionKindFreeText}
	if len(input.Options) == 0 {
		return question
	}
	question.Kind = sharedmodels.QuestionKindSingleChoice
	question.AllowOther = true // the person can always type an answer of their own under the options
	for _, option := range input.Options {
		question.Options = append(question.Options, sharedmodels.QuestionOption{Value: option})
	}
	return question
}

// guardProjectFilePath returns the absolute path of a file inside the project, refusing paths that leave the
// folder and secret files.
func guardProjectFilePath(projectDirectory string, relativePath string) (string, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(relativePath))
	if cleanPath == "." || filepath.IsAbs(cleanPath) || cleanPath == ".." || strings.HasPrefix(cleanPath, ".."+string(filepath.Separator)) {
		return "", agenterrors.NewErrProjectFileRefused(relativePath, "only files inside the project folder can be read")
	}
	if IsSecretFileName(filepath.Base(cleanPath)) {
		return "", agenterrors.NewErrProjectFileRefused(relativePath, "secret files are never read")
	}
	return filepath.Join(projectDirectory, cleanPath), nil
}

// guardLinkTarget follows symbolic links and checks the real file the same way, so a link named notes.txt that
// points at .env, or a link that leaves the project, is refused too.
func guardLinkTarget(projectDirectory string, requestedPath string, absolutePath string) (string, error) {
	realProject, err := filepath.EvalSymlinks(projectDirectory)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, errUnreadableFile.Error())
	}
	realPath, err := filepath.EvalSymlinks(absolutePath)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, errUnreadableFile.Error())
	}
	relativePath, err := filepath.Rel(realProject, realPath)
	if err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, "only files inside the project folder can be read")
	}
	if _, err := guardProjectFilePath(realProject, relativePath); err != nil {
		return "", agenterrors.NewErrProjectFileRefused(requestedPath, "it links to a file that cannot be read")
	}
	return realPath, nil
}

// IsSecretFileName reports whether a file holds secrets: .env, .env.local and the like (but not .env.example),
// the names in secretFileNames and the endings in secretFileExtensions. Case is ignored, because macOS opens .ENV as .env.
func IsSecretFileName(fileName string) bool {
	baseName := strings.ToLower(fileName)
	if containsText(secretFileNames, baseName) || containsText(secretFileExtensions, filepath.Ext(baseName)) {
		return true
	}
	return strings.HasPrefix(baseName, ".env.") && baseName != ".env.example"
}

// ProjectNameOfFolder turns the project folder's name into a valid project name.
func ProjectNameOfFolder(projectDirectory string) string {
	var projectName strings.Builder
	for _, character := range strings.ToLower(filepath.Base(projectDirectory)) {
		isSimple := (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9')
		if isSimple {
			projectName.WriteRune(character)
			continue
		}
		projectName.WriteRune('-')
	}
	simpleName := strings.Trim(projectName.String(), "-")
	if simpleName == "" {
		return defaultProjectName
	}
	return simpleName
}
