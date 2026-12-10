package verify

import (
	"context"
	"encoding/json"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/design"
)

// Agent eval runs are recorded in events.jsonl under run ids that pin the spec hash, the node and the case.
const (
	AgentEvalRunIDPrefix    = "agent-eval-"
	OutcomeCheckEventType   = eventadapters.EventTypeOutcomeCheck // "outcome_check"; S07's twelfth event type
	agentEvalSpecHashLength = 12
	maxAgentEvalRunsPerNode = 50
)

// OutcomeCheckEventData is the data of one outcome_check event: a state check on the final state of one agent eval run.
// It is S07's payload struct for that type.
type OutcomeCheckEventData = eventadapters.OutcomeCheckPayload

// AgentEvalRunID returns the run id an agent eval run must use: agent-eval-<12 hex>-<node id>-<case id>.
func AgentEvalRunID(specHash string, nodeID string, caseID string) string {
	shortHash := specHash
	if len(shortHash) > agentEvalSpecHashLength {
		shortHash = shortHash[:agentEvalSpecHashLength]
	}
	return AgentEvalRunIDPrefix + shortHash + "-" + nodeID + "-" + caseID
}

// AgentEvalRunner runs one agent node on one eval case in a sandbox with no live writes and appends the run's events
// through S07's EventRepository under runID, in the producer-contract order of S54 §4.4 (D20). S58's
// NewAgentSDKEvalRunner satisfies it by its method set; S54 never names S58's type, and S58 never names this one.
type AgentEvalRunner interface {
	RunAgentEval(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runID string, caseID string, caseInput json.RawMessage) error
}

// eventLogTrajectorySource reads recorded agent eval runs from events.jsonl.
type eventLogTrajectorySource struct {
	eventRepository sharedrepositories.EventRepository
	specService     design.SpecService
}

// NewEventLogTrajectorySource returns the production AgentTrajectorySource over events.jsonl (replaces NewNoTrajectorySource in wiring).
func NewEventLogTrajectorySource(eventRepository sharedrepositories.EventRepository, specService design.SpecService) AgentTrajectorySource {
	return &eventLogTrajectorySource{eventRepository: eventRepository, specService: specService}
}

// agentEvalRunGroup is the events of one recorded agent eval run, in file order.
type agentEvalRunGroup struct {
	runID  string
	caseID string
	events []eventadapters.Event
}

// CollectTrajectories returns the last recorded eval runs of one agent node for this exact spec (R22, R23).
func (source *eventLogTrajectorySource) CollectTrajectories(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) ([]AgentTrajectory, error) {
	// 1. Hash the spec: runs of an older spec have another run id prefix and are never judged.
	specHash, err := source.specService.SpecHash(spec)
	if err != nil {
		return nil, err
	}

	// 2. Read the event log once.
	events, err := source.eventRepository.ListEvents()
	if err != nil {
		return nil, err
	}

	// 3. Group this node's runs in first-seen order and keep only the newest ones.
	groups := groupAgentEvalRuns(events, AgentEvalRunID(specHash, node.ID, ""))
	if len(groups) > maxAgentEvalRunsPerNode {
		groups = groups[len(groups)-maxAgentEvalRunsPerNode:]
	}

	// 4. Turn every run into a trajectory; a run that cannot be read keeps only its infra reason.
	trajectories := []AgentTrajectory{}
	for _, group := range groups {
		trajectories = append(trajectories, agentEvalTrajectory(group))
	}
	return trajectories, nil
}

// groupAgentEvalRuns collects the events whose run id starts with the prefix and has a case id after it,
// one group per run id in the order the run first appears. Every other event is ignored.
func groupAgentEvalRuns(events []eventadapters.Event, runIDPrefix string) []*agentEvalRunGroup {
	groups := []*agentEvalRunGroup{}
	groupsByRunID := map[string]*agentEvalRunGroup{}
	for _, event := range events {
		caseID, isThisNodesRun := strings.CutPrefix(event.RunID, runIDPrefix)
		if !isThisNodesRun || caseID == "" {
			continue
		}
		group, found := groupsByRunID[event.RunID]
		if !found {
			group = &agentEvalRunGroup{runID: event.RunID, caseID: caseID}
			groupsByRunID[event.RunID] = group
			groups = append(groups, group)
		}
		group.events = append(group.events, event)
	}
	return groups
}

// agentEvalTrajectory builds one trajectory with its outcome checks. Any event that does not decode makes the
// whole run an infra run, so a broken record is never scored as an agent failure or a pass.
func agentEvalTrajectory(group *agentEvalRunGroup) AgentTrajectory {
	trajectory, err := TrajectoryFromEvents(group.runID, group.caseID, group.events)
	if err != nil {
		return AgentTrajectory{RunID: group.runID, CaseID: group.caseID, InfraReason: err.Error()}
	}
	for position, event := range group.events {
		if event.Type != OutcomeCheckEventType {
			continue
		}
		var data OutcomeCheckEventData
		if err := decodeTrajectoryEventData(group.runID, position+1, event, &data); err != nil {
			return AgentTrajectory{RunID: group.runID, CaseID: group.caseID, InfraReason: err.Error()}
		}
		trajectory.Outcome.Checked = true
		trajectory.Outcome.Checks = append(trajectory.Outcome.Checks, OutcomeCheck{Assertion: data.Assertion, Passed: data.Passed, Message: data.Message})
	}
	return trajectory
}
