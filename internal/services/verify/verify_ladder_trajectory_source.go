package verify

import (
	"context"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// Agent eval runs are recorded in events.jsonl under run ids that pin the spec hash, the node and the case.
const (
	AgentEvalRunIDPrefix    = "agent-eval-"
	OutcomeCheckEventType   = eventadapters.EventTypeOutcomeCheck // "outcome_check"; S07's twelfth event type
	agentEvalSpecHashLength = 12
	MaxAgentEvalRunsPerNode = 50
)

// AgentEvalRunID returns the run id an agent eval run must use: agent-eval-<12 hex>-<node id>-<case id>.
func AgentEvalRunID(specHash string, nodeID string, caseID string) string {
	shortHash := specHash
	if len(shortHash) > agentEvalSpecHashLength {
		shortHash = shortHash[:agentEvalSpecHashLength]
	}
	return AgentEvalRunIDPrefix + shortHash + "-" + nodeID + "-" + caseID
}

// eventLogTrajectorySource reads recorded agent eval runs from events.jsonl.
type eventLogTrajectorySource struct {
	eventRepository types.EventRepository
	specService     types.SpecService
}

// NewEventLogTrajectorySource returns the production AgentTrajectorySource over events.jsonl (replaces NewNoTrajectorySource in wiring).
func NewEventLogTrajectorySource(eventRepository types.EventRepository, specService types.SpecService) types.AgentTrajectorySource {
	return &eventLogTrajectorySource{eventRepository: eventRepository, specService: specService}
}

// agentEvalRunGroup is the events of one recorded agent eval run, in file order.
type agentEvalRunGroup struct {
	runID  string
	caseID string
	events []types.Event
}

// CollectTrajectories returns the last recorded eval runs of one agent node for this exact spec (R22, R23).
func (source *eventLogTrajectorySource) CollectTrajectories(ctx context.Context, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) ([]types.AgentTrajectory, error) {
	// 1. Hash the spec: runs of an older spec have another run id prefix and are never judged.
	specHash, err := source.specService.SpecHash(spec)
	if err != nil {
		return nil, err
	}

	// 2. Read the event log once. This is strict, because the events prove what the agent did: a line that cannot be read
	//    could be the one that fails the run.
	events, err := source.eventRepository.ListEvents()
	if err != nil {
		return nil, err
	}

	// 3. Group this node's runs in first-seen order and keep only the newest ones.
	groups := groupAgentEvalRuns(events, AgentEvalRunID(specHash, node.ID, ""))
	if len(groups) > MaxAgentEvalRunsPerNode {
		groups = groups[len(groups)-MaxAgentEvalRunsPerNode:]
	}

	// 4. Turn every run into a trajectory; a run that cannot be read keeps only its infra reason.
	trajectories := []types.AgentTrajectory{}
	for _, group := range groups {
		trajectories = append(trajectories, agentEvalTrajectory(group))
	}
	return trajectories, nil
}

// groupAgentEvalRuns collects the events whose run id starts with the prefix and has a case id after it,
// one group per run id in the order the run first appears. Every other event is ignored.
func groupAgentEvalRuns(events []types.Event, runIDPrefix string) []*agentEvalRunGroup {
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
func agentEvalTrajectory(group *agentEvalRunGroup) types.AgentTrajectory {
	trajectory, err := TrajectoryFromEvents(group.runID, group.caseID, group.events)
	if err != nil {
		return types.AgentTrajectory{RunID: group.runID, CaseID: group.caseID, InfraReason: err.Error()}
	}
	for position, event := range group.events {
		if event.Type != OutcomeCheckEventType {
			continue
		}
		var data types.OutcomeCheckEventData
		if err := decodeTrajectoryEventData(group.runID, position+1, event, &data); err != nil {
			return types.AgentTrajectory{RunID: group.runID, CaseID: group.caseID, InfraReason: err.Error()}
		}
		trajectory.Outcome.Checked = true
		trajectory.Outcome.Checks = append(trajectory.Outcome.Checks, types.OutcomeCheck(data))
	}
	return trajectory
}
