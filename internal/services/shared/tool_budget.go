package shared

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"unicode"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// The exact sentences of the S10 step 3 table. A model reads them in a gate reason.
const (
	ToolBudgetRepeatText          = "You already have this."
	ToolBudgetFailedBeforeText    = "This failed before. Use another page or answer unknown."
	ToolBudgetLeftNoteFormat      = "%d web actions left. Prefer to answer now."
	ToolBudgetLastTurnPrompt      = "Answer with what you have, or unknown."
	ToolBudgetNoUsefulTextReason  = "Two web actions in a row gave no new useful text; stop searching. " + ToolBudgetLastTurnPrompt
	ToolBudgetSimilarSearchText   = "A very similar search was already run; use these earlier results."
	ToolBudgetRemovedReasonFormat = "%s was refused twice and is removed for this task."
)

// Short reasons of tool_limit events.
const (
	ToolLimitReasonWebAction     = "web_action_limit"
	ToolLimitReasonToolCall      = "tool_call_limit"
	ToolLimitReasonNoUsefulText  = "no_new_useful_text"
	ToolLimitReasonRefusedTwice  = "refused_twice"
	ToolBudgetSearchFamily       = "search_web"
	ToolBudgetReadFamily         = "read_page"
	ToolBudgetWebSearchTool      = "WebSearch"
	ToolBudgetWebFetchTool       = "WebFetch"
	ToolBudgetProductSearchTool  = "search_web"
	ToolBudgetProductReadTool    = "read_page"
	toolBudgetDefaultSearchCalls = 2
	toolBudgetDefaultReadCalls   = 3
	toolBudgetDefaultWebCalls    = 12
	toolBudgetDeepWebCalls       = 40
	toolBudgetDeepPerQuestion    = 8
	toolBudgetNormalPerQuestion  = 3
	toolBudgetShortWordLength    = 3
)

// ToolBudget counts the calls of one task and says when to stop. It is pure Go: no I/O, no globals.
type ToolBudget struct {
	MaxCallsByTool map[string]int // "search_web": 2, "read_page": 3
	MaxWebCalls    int            // this task's web calls
	MaxRounds      int            // the task's rounds; max_turns on the wire is MaxRounds + 2
	MaxToolCalls   int            // this task's total tool calls; 0 means only the per-tool map
	Role           string
	Question       string
	SharedWeb      *WebCallLimiter // shared by the whole research run, if any
	webCallsZero   bool            // the profile explicitly lowered the research web limit to 0
	toolCallsZero  bool            // the profile explicitly lowered the total tool call limit to 0

	mutex             sync.Mutex
	callsByTool       map[string]int
	usedCallsByFamily map[string]int
	totalToolCalls    int
	webCalls          int
	used              int
	repeated          int
	refused           int
	savedResults      map[string]string
	failedInputs      map[string]bool
	pendingKeys       map[string]string
	pendingTools      map[string]string
	pendingInputs     map[string]string
	inFlight          map[string]bool
	allowedWaiting    map[string]int      // allowed calls per key whose result has not arrived
	uncheckedIDs      map[string][]string // tool_use_ids seen in a tool_call event, per key, not yet checked (oldest first)
	decisionByID      map[string]bool     // for a checked tool_use_id: true when allowed, false when denied
	unboundDecisions  map[string][]bool   // decisions per key made before their tool_call event arrived (oldest first)
	searchResults     map[string][]string
	refusalsByTool    map[string]int
	removedTools      map[string]bool
	uselessWebInRow   int
	stopNoUseful      bool
	limitReached      bool
	limitRule         string
	limitReason       string
	notifiedLimits    map[string]bool
	lastTurnTaken     bool
	initialized       bool
}

// ToolBudgetStats is a snapshot of the counters, to show what a task did.
type ToolBudgetStats struct {
	Used           int
	Repeated       int
	Refused        int
	WebCalls       int
	TotalToolCalls int
	CallsByTool    map[string]int
}

// ToolBudgetState is the saved counter state used when a crashed run resumes.
type ToolBudgetState struct {
	Used           int
	Repeated       int
	Refused        int
	WebCalls       int
	TotalToolCalls int
	CallsByTool    map[string]int
	LimitReached   bool
}

// ToolBudgetOptions builds one task budget.
type ToolBudgetOptions struct {
	Role           string
	Question       string
	MaxCallsByTool map[string]int
	MaxWebCalls    int
	MaxRounds      int
	MaxToolCalls   int
	SharedWeb      *WebCallLimiter
	WebCallsZero   bool
	ToolCallsZero  bool
	InitialState   ToolBudgetState
}

// WebCallLimiter is the shared web action cap of one research run. It is safe for parallel topics.
type WebCallLimiter struct {
	mutex        sync.Mutex
	total        int
	used         int
	perQuestion  int
	deepResearch bool
}

// NewResearchWebLimiter makes the shared cap: 12 actions normally and 3 per question, or 40 actions and
// 8 per question for explicit deep research (S10 step 6; S10 step 1 LookupPlan.MaxWebCalls default 3).
func NewResearchWebLimiter(deepResearch bool) *WebCallLimiter {
	if deepResearch {
		return &WebCallLimiter{total: toolBudgetDeepWebCalls, perQuestion: toolBudgetDeepPerQuestion, deepResearch: true}
	}
	return &WebCallLimiter{total: toolBudgetDefaultWebCalls, perQuestion: toolBudgetNormalPerQuestion}
}

// Total returns the whole run's web action limit.
func (limiter *WebCallLimiter) Total() int {
	if limiter == nil {
		return 0
	}
	return limiter.total
}

// PerQuestion returns the most web actions one question of this run may use.
func (limiter *WebCallLimiter) PerQuestion() int {
	if limiter == nil {
		return 0
	}
	return limiter.perQuestion
}

// Used returns how many web actions the whole run has started.
func (limiter *WebCallLimiter) Used() int {
	if limiter == nil {
		return 0
	}
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	return limiter.used
}

// DeepResearch reports whether this limiter raised the limits for an explicit user request.
func (limiter *WebCallLimiter) DeepResearch() bool {
	return limiter != nil && limiter.deepResearch
}

// RestoreUsed seeds the shared limiter with the web actions a resumed run already used.
func (limiter *WebCallLimiter) RestoreUsed(used int) {
	if limiter == nil || used <= 0 {
		return
	}
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	limiter.used = used
}

// hasRoomLocked reports whether the shared limiter has room, without taking its own lock twice.
func (limiter *WebCallLimiter) hasRoomLocked() bool {
	if limiter == nil {
		return true
	}
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	return limiter.used < limiter.total
}

// consumeLocked takes one shared web action.
func (limiter *WebCallLimiter) consumeLocked() bool {
	if limiter == nil {
		return true
	}
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()
	if limiter.used >= limiter.total {
		return false
	}
	limiter.used++
	return true
}

// NewToolBudget builds a budget with the given options and restores saved counters when present.
func NewToolBudget(options ToolBudgetOptions) *ToolBudget {
	budget := &ToolBudget{
		Role: options.Role, Question: options.Question, MaxCallsByTool: options.MaxCallsByTool,
		MaxWebCalls: options.MaxWebCalls, MaxRounds: options.MaxRounds,
		MaxToolCalls: options.MaxToolCalls, SharedWeb: options.SharedWeb, webCallsZero: options.WebCallsZero,
		toolCallsZero: options.ToolCallsZero,
	}
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	budget.ensureLocked()
	budget.restoreLocked(options.InitialState)
	return budget
}

// ensureLocked makes every map nil-safe. The caller holds mutex.
func (budget *ToolBudget) ensureLocked() {
	if budget.initialized {
		return
	}
	budget.callsByTool = map[string]int{}
	budget.usedCallsByFamily = map[string]int{}
	budget.savedResults = map[string]string{}
	budget.failedInputs = map[string]bool{}
	budget.pendingKeys = map[string]string{}
	budget.pendingTools = map[string]string{}
	budget.pendingInputs = map[string]string{}
	budget.inFlight = map[string]bool{}
	budget.allowedWaiting = map[string]int{}
	budget.uncheckedIDs = map[string][]string{}
	budget.decisionByID = map[string]bool{}
	budget.unboundDecisions = map[string][]bool{}
	budget.searchResults = map[string][]string{}
	budget.refusalsByTool = map[string]int{}
	budget.removedTools = map[string]bool{}
	budget.notifiedLimits = map[string]bool{}
	budget.initialized = true
}

// restoreLocked puts saved counters back, so a resumed run does not start at zero.
func (budget *ToolBudget) restoreLocked(state ToolBudgetState) {
	budget.used = state.Used
	budget.repeated = state.Repeated
	budget.refused = state.Refused
	budget.webCalls = state.WebCalls
	budget.totalToolCalls = state.TotalToolCalls
	budget.limitReached = state.LimitReached
	if budget.limitReached {
		budget.limitRule = sharedmodels.RuleToolBudgetLimit
		budget.limitReason = ToolBudgetLastTurnPrompt
	}
	for toolName, count := range state.CallsByTool {
		budget.callsByTool[toolName] = count
		budget.usedCallsByFamily[toolFamily(toolName)] += count
	}
}

// CheckToolCall satisfies types.ToolCallBudget and is CheckCall with the interface's name.
func (budget *ToolBudget) CheckToolCall(toolName string, inputJSON json.RawMessage) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	return budget.CheckCall(toolName, inputJSON)
}

// CheckCall answers whether one tool call may start, counting it before it starts. It also returns the
// tool_limit notices that must be written as events.
func (budget *ToolBudget) CheckCall(toolName string, inputJSON json.RawMessage) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	budget.ensureLocked()

	decision, notices := budget.decideCallLocked(toolName, inputJSON)
	// Remember the decision until the result arrives, so a denial's own error result is not taken for a failed
	// fetch. Known limits: a call allowed here that the host then fails closed (gate timeout) is matched to its
	// SDK error and marks the input failed; a tool_call input over 32 KB is capped by the adapter, so its key
	// differs from this one and the call is not matched.
	key := toolCallKey(toolName, inputJSON)
	budget.bindDecisionToIDLocked(key, decision.Allow)
	if decision.Allow {
		budget.allowedWaiting[key]++
	}
	return decision, notices
}

// bindDecisionToIDLocked gives the decision to the oldest tool_use_id seen for this key and not yet checked.
// When the tool_call event has not arrived yet (the gate came first), the decision waits in a per-key queue and
// ObserveToolCall takes it later. Either order ends with every decision bound to its own id.
func (budget *ToolBudget) bindDecisionToIDLocked(key string, allowed bool) {
	waitingIDs := budget.uncheckedIDs[key]
	if len(waitingIDs) == 0 {
		budget.unboundDecisions[key] = append(budget.unboundDecisions[key], allowed)
		return
	}
	budget.decisionByID[waitingIDs[0]] = allowed
	if len(waitingIDs) == 1 {
		delete(budget.uncheckedIDs, key)
		return
	}
	budget.uncheckedIDs[key] = waitingIDs[1:]
}

// decideCallLocked applies the budget rules in order. The caller holds mutex.
func (budget *ToolBudget) decideCallLocked(toolName string, inputJSON json.RawMessage) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	if budget.limitReached {
		budget.refused++
		rule, reason := budget.limitRule, budget.limitReason
		if rule == "" {
			rule, reason = sharedmodels.RuleToolBudgetLimit, ToolBudgetLastTurnPrompt
		}
		return denyBudget(rule, reason), nil
	}
	if decision, refused := budget.checkRemovedLocked(toolName); refused {
		return decision, nil
	}
	key := toolCallKey(toolName, inputJSON)
	if decision, notices, refused := budget.checkFailedLocked(toolName, key); refused {
		return decision, notices
	}
	if decision, handled := budget.checkRepeatLocked(key); handled {
		return decision, nil
	}
	if decision, notices, refused := budget.checkSimilarSearchLocked(toolName, inputJSON); refused {
		return decision, notices
	}
	if budget.stopNoUseful && isWebTool(toolName) {
		budget.refused++
		return denyBudget(sharedmodels.RuleToolBudgetNoUsefulText, ToolBudgetNoUsefulTextReason), nil
	}
	return budget.allowOrLimitLocked(toolName, key)
}

// checkRemovedLocked refuses a tool removed after two refusals.
func (budget *ToolBudget) checkRemovedLocked(toolName string) (sharedmodels.ToolCallDecision, bool) {
	if !budget.removedTools[toolName] && !budget.removedTools[toolFamily(toolName)] {
		return sharedmodels.ToolCallDecision{}, false
	}
	budget.refused++
	return denyBudget(sharedmodels.RuleToolBudgetRefusedTwice, fmt.Sprintf(ToolBudgetRemovedReasonFormat, toolName)), true
}

// checkFailedLocked refuses an input that failed before, with the exact sentence.
func (budget *ToolBudget) checkFailedLocked(toolName string, key string) (sharedmodels.ToolCallDecision, []types.ToolLimitData, bool) {
	if !budget.failedInputs[key] {
		return sharedmodels.ToolCallDecision{}, nil, false
	}
	budget.refused++
	notices := budget.noteRefusalLocked(toolName)
	return denyBudget(sharedmodels.RuleToolBudgetFailedBefore, ToolBudgetFailedBeforeText), notices, true
}

// checkRepeatLocked gives the saved result for the same tool and input, counting the repeat apart from used calls
// without consuming any used, web, per-tool or shared budget.
func (budget *ToolBudget) checkRepeatLocked(key string) (sharedmodels.ToolCallDecision, bool) {
	saved, hasSaved := budget.savedResults[key]
	if !hasSaved && !budget.inFlight[key] {
		return sharedmodels.ToolCallDecision{}, false
	}
	budget.repeated++
	reason := ToolBudgetRepeatText
	if hasSaved {
		reason += "\n" + saved
	}
	return sharedmodels.ToolCallDecision{
		Allow: false, Rule: sharedmodels.RuleToolBudgetRepeat, Reason: reason,
	}, true
}

// checkSimilarSearchLocked refuses a search whose words are the same in another order and shows the earlier results.
func (budget *ToolBudget) checkSimilarSearchLocked(toolName string, inputJSON json.RawMessage) (sharedmodels.ToolCallDecision, []types.ToolLimitData, bool) {
	if toolFamily(toolName) != ToolBudgetSearchFamily {
		return sharedmodels.ToolCallDecision{}, nil, false
	}
	normalizedQuery := normalizedSearchQuery(inputJSON)
	if normalizedQuery == "" {
		return sharedmodels.ToolCallDecision{}, nil, false
	}
	earlierResults, found := budget.searchResults[normalizedQuery]
	if !found {
		return sharedmodels.ToolCallDecision{}, nil, false
	}
	budget.refused++
	notices := budget.noteRefusalLocked(toolName)
	reason := ToolBudgetSimilarSearchText
	if len(earlierResults) > 0 {
		reason += "\n" + strings.Join(earlierResults, "\n")
	}
	return denyBudget(sharedmodels.RuleToolBudgetSimilarSearch, reason), notices, true
}

// allowOrLimitLocked allows a new call and adds the 2-left note, or refuses it when a total limit is reached.
func (budget *ToolBudget) allowOrLimitLocked(toolName string, key string) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	if !budget.perToolHasRoomLocked(toolName) {
		return budget.refusePerToolLimitLocked(toolName)
	}
	allowed, notices, remainingNote := budget.consumeLocked(toolName)
	if !allowed {
		return denyBudget(sharedmodels.RuleToolBudgetLimit, ToolBudgetLastTurnPrompt), notices
	}
	budget.inFlight[key] = true
	reason := remainingNote
	if budget.reachedTotalLimit(toolName) {
		budget.setLimitReachedLocked(sharedmodels.RuleToolBudgetLimit, ToolBudgetLastTurnPrompt)
		limitTool, limitCount, limitReason := budget.totalLimitDetails(toolName)
		notices = append(notices, budget.limitNoticeLocked("total:"+limitReason, limitTool, limitCount, limitReason)...)
	}
	return sharedmodels.ToolCallDecision{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: reason}, notices
}

// refusePerToolLimitLocked denies only this tool when its own cap is full. It does not stop the task; two such
// refusals remove the tool for this task through the ordinary refusal rule.
func (budget *ToolBudget) refusePerToolLimitLocked(toolName string) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	budget.refused++
	notices := budget.noteRefusalLocked(toolName)
	capValue, _ := budget.perToolCap(toolName)
	notices = append(notices, budget.limitNoticeLocked(toolName+":per_tool", toolName, capValue, ToolLimitReasonToolCall)...)
	reason := fmt.Sprintf("%s reached its limit of %d calls. Use another tool or answer unknown.", toolName, capValue)
	return denyBudget(sharedmodels.RuleToolBudgetLimit, reason), notices
}

// perToolHasRoomLocked reports whether the tool's own cap still has room. A named cap of 0 allows no call.
func (budget *ToolBudget) perToolHasRoomLocked(toolName string) bool {
	capValue, hasCap := budget.perToolCap(toolName)
	if !hasCap {
		return true
	}
	familyCount := budget.callsByTool[toolName]
	if family := toolFamily(toolName); family != toolName {
		familyCount = budget.usedCallsByFamily[family]
	}
	return familyCount < capValue
}

// perToolCap reads the cap of a tool by exact name or by its family name, and whether the profile named one.
func (budget *ToolBudget) perToolCap(toolName string) (int, bool) {
	if value, found := budget.MaxCallsByTool[toolName]; found {
		return value, true
	}
	if value, found := budget.MaxCallsByTool[toolFamily(toolName)]; found {
		return value, true
	}
	return 0, false
}

// consumeLocked checks every limit and then takes one call place.
func (budget *ToolBudget) consumeLocked(toolName string) (bool, []types.ToolLimitData, string) {
	remainingNote := ""
	isWeb := isWebTool(toolName)
	if isWeb {
		allowed, notices, note := budget.webCallRoomLocked(toolName)
		if !allowed {
			return false, notices, ""
		}
		remainingNote = note
	}
	if allowed, notices := budget.checkToolCallRoomLocked(toolName); !allowed {
		return false, notices, ""
	}
	if isWeb && budget.SharedWeb != nil && !budget.SharedWeb.consumeLocked() {
		return false, budget.limitOnRefusalLocked(toolName, ToolLimitReasonWebAction, budget.SharedWeb.Used()), ""
	}
	budget.recordConsumedCallLocked(toolName, isWeb)
	return true, nil, remainingNote
}

// webCallRoomLocked checks the web caps and the shared web limiter, returning the 2-left note when one applies.
func (budget *ToolBudget) webCallRoomLocked(toolName string) (bool, []types.ToolLimitData, string) {
	if budget.webCallsZero {
		return false, budget.limitOnRefusalLocked(toolName, ToolLimitReasonWebAction, budget.webCalls), ""
	}
	remainingNote := ""
	if budget.MaxWebCalls > 0 {
		remaining := budget.MaxWebCalls - budget.webCalls
		if remaining <= 0 {
			return false, budget.limitOnRefusalLocked(toolName, ToolLimitReasonWebAction, budget.webCalls), ""
		}
		if remaining == 2 {
			remainingNote = fmt.Sprintf(ToolBudgetLeftNoteFormat, remaining)
		}
	}
	if !budget.SharedWeb.hasRoomLocked() {
		return false, budget.limitOnRefusalLocked(toolName, ToolLimitReasonWebAction, budget.SharedWeb.Used()), ""
	}
	return true, nil, remainingNote
}

// checkToolCallRoomLocked checks the whole-task tool call caps.
func (budget *ToolBudget) checkToolCallRoomLocked(toolName string) (bool, []types.ToolLimitData) {
	if budget.toolCallsZero {
		return false, budget.limitOnRefusalLocked(toolName, ToolLimitReasonToolCall, 0)
	}
	if budget.MaxToolCalls > 0 && budget.totalToolCalls >= budget.MaxToolCalls {
		return false, budget.limitOnRefusalLocked(toolName, ToolLimitReasonToolCall, budget.totalToolCalls)
	}
	return true, nil
}

// recordConsumedCallLocked takes one call place after every limit passed.
func (budget *ToolBudget) recordConsumedCallLocked(toolName string, isWeb bool) {
	budget.totalToolCalls++
	budget.callsByTool[toolName]++
	budget.usedCallsByFamily[toolFamily(toolName)]++
	if isWeb {
		budget.webCalls++
	}
	budget.used++
}

// limitOnRefusalLocked marks the global limit reached when a call was refused past it.
func (budget *ToolBudget) limitOnRefusalLocked(toolName string, reason string, count int) []types.ToolLimitData {
	budget.refused++
	budget.setLimitReachedLocked(sharedmodels.RuleToolBudgetLimit, ToolBudgetLastTurnPrompt)
	return budget.limitNoticeLocked("refused:"+reason, toolName, count, reason)
}

// setLimitReachedLocked marks the total limit reached with the rule and reason later refusals return.
func (budget *ToolBudget) setLimitReachedLocked(rule string, reason string) {
	budget.limitReached = true
	budget.limitRule = rule
	budget.limitReason = reason
}

// reachedTotalLimit reports whether the task used its last allowed call place.
func (budget *ToolBudget) reachedTotalLimit(toolName string) bool {
	webFull := isWebTool(toolName) && budget.MaxWebCalls > 0 && budget.webCalls >= budget.MaxWebCalls
	sharedFull := isWebTool(toolName) && budget.SharedWeb != nil && budget.SharedWeb.Used() >= budget.SharedWeb.Total()
	toolFull := budget.MaxToolCalls > 0 && budget.totalToolCalls >= budget.MaxToolCalls
	return webFull || sharedFull || toolFull
}

// totalLimitDetails names the limit that was reached, for the event.
func (budget *ToolBudget) totalLimitDetails(toolName string) (string, int, string) {
	if isWebTool(toolName) {
		if budget.SharedWeb != nil && budget.SharedWeb.Used() >= budget.SharedWeb.Total() {
			return toolName, budget.SharedWeb.Used(), ToolLimitReasonWebAction
		}
		return toolName, budget.webCalls, ToolLimitReasonWebAction
	}
	return toolName, budget.totalToolCalls, ToolLimitReasonToolCall
}

// limitNoticeLocked sends a tool_limit notice once per limit key.
func (budget *ToolBudget) limitNoticeLocked(limitKey string, toolName string, count int, reason string) []types.ToolLimitData {
	if budget.notifiedLimits[limitKey] {
		return nil
	}
	budget.notifiedLimits[limitKey] = true
	return []types.ToolLimitData{{Role: budget.Role, Tool: toolName, Count: count, Reason: reason}}
}

// noteRefusalLocked counts one refusal of a tool and removes it after the second.
func (budget *ToolBudget) noteRefusalLocked(toolName string) []types.ToolLimitData {
	budget.refusalsByTool[toolName]++
	if budget.refusalsByTool[toolName] < 2 {
		return nil
	}
	budget.removedTools[toolName] = true
	if budget.notifiedLimits[toolName+":refused_twice"] {
		return nil
	}
	budget.notifiedLimits[toolName+":refused_twice"] = true
	return []types.ToolLimitData{{Role: budget.Role, Tool: toolName, Count: 2, Reason: ToolLimitReasonRefusedTwice}}
}

// ObserveToolCall remembers which input a tool_use_id belongs to. It does not mark the call in flight: the host
// sends this event before the gate asks CheckCall, and only CheckCall may decide the call is running.
func (budget *ToolBudget) ObserveToolCall(toolUseID string, toolName string, inputJSON json.RawMessage) {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	budget.ensureLocked()
	key := toolCallKey(toolName, inputJSON)
	budget.pendingKeys[toolUseID] = key
	budget.pendingTools[toolUseID] = toolName
	budget.pendingInputs[toolUseID] = string(inputJSON)
	waitingDecisions := budget.unboundDecisions[key]
	if len(waitingDecisions) == 0 {
		budget.uncheckedIDs[key] = append(budget.uncheckedIDs[key], toolUseID)
		return
	}
	// The gate was asked first: this id takes the oldest decision made for its key.
	budget.decisionByID[toolUseID] = waitingDecisions[0]
	if len(waitingDecisions) == 1 {
		delete(budget.unboundDecisions, key)
		return
	}
	budget.unboundDecisions[key] = waitingDecisions[1:]
}

// ObserveToolResult saves a successful result for repeats, or marks a failed input so it is refused next time.
func (budget *ToolBudget) ObserveToolResult(toolUseID string, isError bool, text string) []types.ToolLimitData {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	budget.ensureLocked()
	key, found := budget.pendingKeys[toolUseID]
	if !found {
		return nil
	}
	toolName := budget.pendingTools[toolUseID]
	inputJSON := budget.pendingInputs[toolUseID]
	delete(budget.pendingKeys, toolUseID)
	delete(budget.pendingTools, toolUseID)
	delete(budget.pendingInputs, toolUseID)
	budget.dropUncheckedIDLocked(key, toolUseID)
	allowed, decided := budget.decisionByID[toolUseID]
	delete(budget.decisionByID, toolUseID)
	if decided && !allowed {
		// The result of a call the budget denied: it says nothing about the input.
		return nil
	}
	if !decided || budget.allowedWaiting[key] == 0 {
		// The call never passed an allowed check, for example the gate refused it by another rule.
		return nil
	}
	budget.allowedWaiting[key]--
	if budget.allowedWaiting[key] == 0 {
		delete(budget.inFlight, key)
	}
	if isError {
		budget.failedInputs[key] = true
		return nil
	}
	budget.savedResults[key] = text
	if toolFamily(toolName) == ToolBudgetSearchFamily {
		budget.rememberSearchResultLocked(inputJSON, text)
	}
	if !isWebTool(toolName) {
		return nil
	}
	return budget.observeWebTextLocked(toolName, text)
}

// dropUncheckedIDLocked forgets an id that got its result without ever being checked, for example a call the
// gate refused by a non-budget rule, so it cannot take the decision of a later call.
func (budget *ToolBudget) dropUncheckedIDLocked(key string, toolUseID string) {
	remainingIDs := []string{}
	for _, waitingID := range budget.uncheckedIDs[key] {
		if waitingID != toolUseID {
			remainingIDs = append(remainingIDs, waitingID)
		}
	}
	if len(remainingIDs) == 0 {
		delete(budget.uncheckedIDs, key)
		return
	}
	budget.uncheckedIDs[key] = remainingIDs
}

// rememberSearchResultLocked keeps a search result under its normalized query, for the similar-search rule.
func (budget *ToolBudget) rememberSearchResultLocked(inputJSON string, text string) {
	normalizedQuery := normalizedSearchQuery(json.RawMessage(inputJSON))
	if normalizedQuery == "" {
		return
	}
	budget.searchResults[normalizedQuery] = append(budget.searchResults[normalizedQuery], text)
}

// observeWebTextLocked checks whether a web result has words of the question and stops after two useless ones.
func (budget *ToolBudget) observeWebTextLocked(toolName string, text string) []types.ToolLimitData {
	if textHasQuestionWord(text, budget.Question) {
		budget.uselessWebInRow = 0
		return nil
	}
	budget.uselessWebInRow++
	if budget.uselessWebInRow < 2 || budget.stopNoUseful {
		return nil
	}
	budget.stopNoUseful = true
	return budget.limitNoticeLocked("stop:"+ToolLimitReasonNoUsefulText, toolName, budget.webCalls, ToolLimitReasonNoUsefulText)
}

// RecordRefusal notes a refusal from outside the budget, such as the gate's path rules.
func (budget *ToolBudget) RecordRefusal(toolName string) []types.ToolLimitData {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	budget.ensureLocked()
	budget.refused++
	return budget.noteRefusalLocked(toolName)
}

// LimitReached says the task reached a limit and needs one last answer turn without tools.
func (budget *ToolBudget) LimitReached() bool {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	return budget.limitReached
}

// TakeLastTurn reports whether the one last answer turn may run now, and marks it taken.
func (budget *ToolBudget) TakeLastTurn() bool {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	if budget.lastTurnTaken {
		return false
	}
	budget.lastTurnTaken = true
	return true
}

// LastTurnTaken reports whether the one last answer turn already ran.
func (budget *ToolBudget) LastTurnTaken() bool {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	return budget.lastTurnTaken
}

// Stats returns the counters of the task.
func (budget *ToolBudget) Stats() ToolBudgetStats {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	return budget.statsLocked()
}

// statsLocked copies the counters. The caller holds the mutex.
func (budget *ToolBudget) statsLocked() ToolBudgetStats {
	callsByTool := map[string]int{}
	for toolName, count := range budget.callsByTool {
		callsByTool[toolName] = count
	}
	return ToolBudgetStats{
		Used: budget.used, Repeated: budget.repeated, Refused: budget.refused,
		WebCalls: budget.webCalls, TotalToolCalls: budget.totalToolCalls, CallsByTool: callsByTool,
	}
}

// Snapshot returns the counters to save, so a resumed run continues them, read under one lock.
func (budget *ToolBudget) Snapshot() ToolBudgetState {
	budget.mutex.Lock()
	defer budget.mutex.Unlock()
	stats := budget.statsLocked()
	return ToolBudgetState{
		Used: stats.Used, Repeated: stats.Repeated, Refused: stats.Refused,
		WebCalls: stats.WebCalls, TotalToolCalls: stats.TotalToolCalls,
		CallsByTool: stats.CallsByTool, LimitReached: budget.limitReached,
	}
}

// denyBudget is a deny from the budget rules.
func denyBudget(rule string, reason string) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{Allow: false, Capture: false, Rule: rule, Reason: reason}
}

// toolFamily maps the product and SDK names of a web tool to one family.
func toolFamily(toolName string) string {
	switch toolName {
	case ToolBudgetWebSearchTool, ToolBudgetProductSearchTool:
		return ToolBudgetSearchFamily
	case ToolBudgetWebFetchTool, ToolBudgetProductReadTool:
		return ToolBudgetReadFamily
	}
	return toolName
}

// isWebTool reports whether the tool is WebSearch/WebFetch (or search_web/read_page).
func isWebTool(toolName string) bool {
	if toolName == "" {
		return false
	}
	family := toolFamily(toolName)
	return family == ToolBudgetSearchFamily || family == ToolBudgetReadFamily
}

// toolInputKey is one canonical tool name and input, so the same call and input give the same key.
func toolInputKey(toolName string, inputJSON json.RawMessage) string {
	return toolName + "|" + canonicalToolJSON(inputJSON)
}

// toolCallKey is the dedupe key of one tool call: a WebFetch by its normalized URL, a WebSearch by its normalized
// query (case and spacing do not matter), and every other tool by its canonical input.
func toolCallKey(toolName string, inputJSON json.RawMessage) string {
	switch toolFamily(toolName) {
	case ToolBudgetReadFamily:
		if normalizedURL := normalizedFetchURL(inputJSON); normalizedURL != "" {
			return ToolBudgetReadFamily + "|url:" + normalizedURL
		}
	case ToolBudgetSearchFamily:
		if normalizedQuery := normalizedSearchExactQuery(inputJSON); normalizedQuery != "" {
			return ToolBudgetSearchFamily + "|query:" + normalizedQuery
		}
	}
	return toolInputKey(toolName, inputJSON)
}

// normalizedFetchURL reads and normalizes the url of a WebFetch input: trimmed, lowercase scheme and host, no
// fragment. An input without a url returns "".
func normalizedFetchURL(inputJSON json.RawMessage) string {
	var fields map[string]any
	if err := json.Unmarshal(inputJSON, &fields); err != nil {
		return ""
	}
	rawURL, _ := fields["url"].(string)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return strings.ToLower(rawURL)
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	parsed.Host = strings.ToLower(parsed.Host)
	parsed.Fragment = ""
	return parsed.String()
}

// normalizedSearchExactQuery is a WebSearch query with lowercase letters and single spaces, keeping word order.
func normalizedSearchExactQuery(inputJSON json.RawMessage) string {
	query := searchQueryText(inputJSON)
	fields := strings.Fields(strings.ToLower(query))
	if len(fields) == 0 {
		return ""
	}
	return strings.Join(fields, " ")
}

// canonicalToolJSON gives compact JSON with sorted keys; unreadable input stays trimmed text.
func canonicalToolJSON(inputJSON json.RawMessage) string {
	var value any
	if err := json.Unmarshal(inputJSON, &value); err == nil {
		if encoded, err := json.Marshal(value); err == nil {
			return string(encoded)
		}
	}
	return strings.TrimSpace(string(inputJSON))
}

// normalizedSearchQuery sorts the lowercase words of a WebSearch query, so another word order matches.
func normalizedSearchQuery(inputJSON json.RawMessage) string {
	query := searchQueryText(inputJSON)
	words := textWords(query)
	sort.Strings(words)
	return strings.Join(words, " ")
}

// searchQueryText reads the query field of a WebSearch input, or the whole input when it is not an object.
func searchQueryText(inputJSON json.RawMessage) string {
	var fields map[string]any
	if err := json.Unmarshal(inputJSON, &fields); err != nil {
		return string(inputJSON)
	}
	for _, key := range []string{"query", "q", "text"} {
		if value, found := fields[key]; found {
			if text, ok := value.(string); ok {
				return text
			}
		}
	}
	return string(inputJSON)
}

// textWords splits text into lowercase letter/digit words.
func textWords(text string) []string {
	words := []string{}
	current := strings.Builder{}
	for _, character := range strings.ToLower(text) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			current.WriteRune(character)
			continue
		}
		if current.Len() > 0 {
			words = append(words, current.String())
			current.Reset()
		}
	}
	if current.Len() > 0 {
		words = append(words, current.String())
	}
	return words
}

// textHasQuestionWord reports whether the text has any meaningful word of the question.
func textHasQuestionWord(text string, question string) bool {
	questionWords := meaningfulWords(question)
	if len(questionWords) == 0 {
		return true
	}
	resultWords := map[string]bool{}
	for _, word := range textWords(text) {
		resultWords[word] = true
	}
	for _, word := range questionWords {
		if resultWords[word] {
			return true
		}
	}
	return false
}

// meaningfulWords keeps words of three letters or more that are not common stop words.
func meaningfulWords(text string) []string {
	stopWords := map[string]bool{"the": true, "and": true, "for": true, "how": true, "does": true, "what": true, "are": true, "with": true, "you": true, "this": true, "that": true, "from": true}
	words := []string{}
	for _, word := range textWords(text) {
		if len(word) < toolBudgetShortWordLength || stopWords[word] {
			continue
		}
		words = append(words, word)
	}
	return words
}
